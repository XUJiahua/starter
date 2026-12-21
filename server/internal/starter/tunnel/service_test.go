package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	starterdb "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/dbopen"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type serviceFixture struct {
	s          *Service
	db         *gorm.DB
	alice, bob context.Context
	roles      map[string]string
	changes    []Change
	mu         sync.Mutex
}

// Tunnel tests need an initialized platform, not another password-initializer
// regression for every service scenario. Build it once through the real offline
// migrator and governance service, then copy closed SQLite bytes into each test's
// private DB. Business principals, tenants and assignments are freshly created;
// no live DB is shared. PG and the empty-DB testutil.Open path stay unchanged.
var serviceSQLiteBaseline = sync.OnceValues(func() (data []byte, err error) {
	dir, err := os.MkdirTemp("", "starter-tunnel-baseline-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if cleanup := os.RemoveAll(dir); err == nil {
			err = cleanup
		}
	}()
	path := filepath.Join(dir, "baseline.sqlite")
	db, err := gorm.Open(starterdb.SQLite(path), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = migrate.Install(ctx, db); err != nil {
		return nil, err
	}
	if _, err = testfixture.Bootstrap(ctx, db, access.CoreCatalog(), "", nil, nil); err != nil {
		return nil, err
	}
	if err = pool.Close(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > 16*1024*1024 {
		return nil, errors.New("test SQLite baseline exceeds bounded fixture size")
	}
	return os.ReadFile(path)
})

func TestServiceSQLiteBaselineKeepsIndependentDatabasesAndFreshPeople(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") != "" {
		t.Skip("SQLite-only baseline; PG fixtures retain their original setup")
	}
	baseline, err := serviceSQLiteBaseline()
	if err != nil {
		t.Fatal(err)
	}
	first := testutil.OpenSQLiteSnapshot(t, baseline)
	var people, tenants, sessions int64
	if err = first.Model(&identitystore.Account{}).Count(&people).Error; err != nil || people != 1 {
		t.Fatal("baseline must contain only the canonical synthetic platform initializer", err)
	}
	if err = first.Model(&identitystore.Tenant{}).Count(&tenants).Error; err != nil || tenants != 0 {
		t.Fatal("baseline contains business tenants", err)
	}
	if err = first.Model(&identitystore.Session{}).Count(&sessions).Error; err != nil || sessions != 0 {
		t.Fatal("baseline contains sessions", err)
	}
	var platform identitystore.Account
	if err = first.Take(&platform).Error; err != nil {
		t.Fatal(err)
	}
	if err = first.Model(&identitystore.Account{}).Where("id=?", platform.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err = first.Exec("UPDATE starter_v2_schema_migrations SET checksum='tampered'").Error; err != nil || migrate.Check(t.Context(), first) == nil {
		t.Fatal("mutation did not affect the first private database", err)
	}
	second := testutil.OpenSQLiteSnapshot(t, baseline)
	if err = migrate.Check(t.Context(), second); err != nil {
		t.Fatal("another fixture changed the immutable schema baseline", err)
	}
	if err = second.Model(&identitystore.Account{}).Where("id=? AND enabled=?", platform.ID, true).Count(&people).Error; err != nil || people != 1 {
		t.Fatal("account mutation crossed private database copies", err)
	}
	var foreignKeys int
	pool, err := second.DB()
	if err != nil || pool.Stats().MaxOpenConnections != 1 || second.Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error != nil || foreignKeys != 1 {
		t.Fatal("snapshot changed the connection/FK contract", err)
	}
	empty := testutil.Open(t)
	var tables int64
	if err = empty.Raw("SELECT COUNT(*) FROM sqlite_master WHERE name='starter_accounts'").Scan(&tables).Error; err != nil || tables != 0 {
		t.Fatal("general Open no longer returns an empty database", err)
	}
	left, right := setupService(t), setupService(t)
	a, _ := identity.FromContext(left.alice)
	b, _ := identity.FromContext(right.alice)
	if a.Subject == b.Subject {
		t.Fatal("service fixtures reused a business principal")
	}
}

func setupService(t *testing.T) *serviceFixture {
	t.Helper()
	var db *gorm.DB
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		baseline, err := serviceSQLiteBaseline()
		if err != nil {
			t.Fatal(err)
		}
		db = testutil.OpenSQLiteSnapshot(t, baseline)
	} else {
		db = testutil.Open(t)
	}
	f := &serviceFixture{db: db, roles: map[string]string{}}
	if e := migrate.Install(context.Background(), f.db); e != nil {
		t.Fatal(e)
	}
	a, b := identity.GVA(uuid.NewString()), identity.GVA(uuid.NewString())
	f.alice = identity.WithPrincipal(context.Background(), a)
	f.bob = identity.WithPrincipal(context.Background(), b)
	for _, p := range []identity.Principal{a, b} {
		if e := testfixture.Account(context.Background(), f.db, p.Subject); e != nil {
			t.Fatal(e)
		}
	}
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, Spec)
	for _, tenant := range []string{"alpha", "beta"} {
		plan, e := testfixture.Bootstrap(context.Background(), f.db, catalog, tenant, []testfixture.MemberInput{{Subject: a.Subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: b.Subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{a.Subject, b.Subject})
		if e != nil {
			t.Fatal(e)
		}
		f.roles[tenant] = plan.DataRole
	}
	f.s = NewService(f.db, ServiceOptions{ConsoleURL: "https://console.example", AllowedHosts: []string{"edge.example", "other.example"}, OnChange: func(c Change) { f.mu.Lock(); defer f.mu.Unlock(); f.changes = append(f.changes, c) }})
	return f
}
func requireError(t *testing.T, e, want error) {
	t.Helper()
	if !errors.Is(e, want) {
		t.Fatal("unexpected error class", e, want)
	}
}
func createSite(t *testing.T, f *serviceFixture, ctx context.Context, tenant string) Site {
	t.Helper()
	r, e := f.s.CreateSite(ctx, tenant, SiteInput{Title: "Site", Enabled: true})
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func createAgent(t *testing.T, f *serviceFixture, ctx context.Context, site Site) Agent {
	t.Helper()
	r, e := f.s.CreateAgent(ctx, site.TenantID, site.ID, AgentInput{Title: "Agent", Enabled: true, ParentVersion: site.Version})
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func appInput(site Site, host string) ApplicationInput {
	return ApplicationInput{Title: "App", Enabled: true, ParentVersion: site.Version, PublicHost: host, TargetURL: "http://private.example:8080"}
}
func createApp(t *testing.T, f *serviceFixture, ctx context.Context, site Site, host string) Application {
	t.Helper()
	r, e := f.s.CreateApplication(ctx, site.TenantID, site.ID, appInput(site, host))
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func (f *serviceFixture) removePermission(t *testing.T, key string) {
	t.Helper()
	if e := f.db.Table("starter_role_permissions").Where("role_id = ? AND permission_key = ?", f.roles["alpha"], key).Delete(&identitystore.Permission{}).Error; e != nil {
		t.Fatal(e)
	}
}
func TestServiceScopeBeforePaginationAndAncestry(t *testing.T) {
	f := setupService(t)
	own := createSite(t, f, f.alice, "alpha")
	peer := createSite(t, f, f.bob, "alpha")
	foreign := createSite(t, f, f.alice, "beta")
	agent := createAgent(t, f, f.alice, own)
	app := createApp(t, f, f.alice, own, "edge.example")
	createAgent(t, f, f.bob, peer)
	createAgent(t, f, f.alice, foreign)
	for _, hidden := range []Site{peer, foreign} {
		_, e := f.s.GetSite(f.alice, "alpha", hidden.ID)
		requireError(t, e, ErrNotFound)
		_, e = f.s.CreateAgent(f.alice, "alpha", hidden.ID, AgentInput{Title: "forged", Enabled: true, ParentVersion: 1})
		requireError(t, e, ErrNotFound)
		_, e = f.s.CreateApplication(f.alice, "alpha", hidden.ID, appInput(hidden, "other.example"))
		requireError(t, e, ErrNotFound)
	}
	sites, e := f.s.ListSites(f.alice, "alpha", 1, 0)
	if e != nil || len(sites) != 1 || sites[0].ID != own.ID {
		t.Fatal("site scope before pagination failed")
	}
	agents, e := f.s.ListAgents(f.alice, "alpha", 1, 0)
	if e != nil || len(agents) != 1 || agents[0].ID != agent.ID {
		t.Fatal("agent scope before pagination failed")
	}
	apps, e := f.s.ListApplications(f.alice, "alpha", 1, 0)
	if e != nil || len(apps) != 1 || apps[0].ID != app.ID {
		t.Fatal("app scope failed")
	}
	// A child owner alone cannot widen its parent's scope, even for malformed imported rows.
	p, _ := identity.FromContext(f.bob)
	if e = f.db.Model(&Site{}).Where("id = ?", own.ID).Update("owner_id", p.Subject).Error; e != nil {
		t.Fatal(e)
	}
	agents, e = f.s.ListAgents(f.alice, "alpha", 1, 0)
	if e != nil || len(agents) != 0 {
		t.Fatal("foreign parent exposed child")
	}
	_, e = f.s.GetApplication(f.alice, "alpha", app.ID)
	requireError(t, e, ErrNotFound)
	_, e = f.s.ListSites(context.Background(), "alpha", 10, 0)
	requireError(t, e, identity.ErrUnauthenticated)
	_, e = f.s.ListSites(f.alice, "missing", 10, 0)
	requireError(t, e, ErrForbidden)
}
func TestServiceIndependentPermissionsAndLiveRevocation(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	f.removePermission(t, "tunnel.agents.credential")
	_, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	requireError(t, e, ErrForbidden)
	if _, e = f.s.GetAgent(f.alice, "alpha", agent.ID); e != nil {
		t.Fatal("credential removal removed read")
	}
	f.removePermission(t, "tunnel.sites.read")
	_, e = f.s.GetAgent(f.alice, "alpha", agent.ID)
	requireError(t, e, ErrForbidden)
	p, _ := identity.FromContext(f.alice)
	if e = f.db.Table("starter_tenant_members").Where("tenant_id = ? AND account_id = ?", "beta", strings.TrimPrefix(p.Subject, "gva:")).Update("enabled", false).Error; e != nil {
		t.Fatal(e)
	}
	_, e = f.s.ListSites(f.alice, "beta", 10, 0)
	requireError(t, e, ErrForbidden)
}
func TestServiceReadOnlyAndLiveAccount(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	p, _ := identity.FromContext(f.alice)
	if e := f.db.Table("starter_role_permissions").Where("role_id=? AND permission_key NOT LIKE ?", f.roles["alpha"], "%.read").Delete(&identitystore.Permission{}).Error; e != nil {
		t.Fatal(e)
	}

	_, e := f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: "forbidden", Enabled: true}, 1)
	requireError(t, e, ErrForbidden)
	_, e = f.s.CreateSite(f.alice, "alpha", SiteInput{Title: "forbidden", Enabled: true})
	requireError(t, e, ErrForbidden)
	if _, e = f.s.GetSite(f.alice, "alpha", site.ID); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Table("starter_accounts").Where("id = ?", strings.TrimPrefix(p.Subject, "gva:")).Update("enabled", false).Error; e != nil {
		t.Fatal(e)
	}
	_, e = f.s.GetSite(f.alice, "alpha", site.ID)
	requireError(t, e, identity.ErrUnauthenticated)
}
func TestServiceVersionAndSoftDelete(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	requireError(t, f.s.DeleteSite(f.alice, "alpha", site.ID, 1), ErrConflict)
	updated, e := f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: "Renamed", Enabled: true}, 1)
	if e != nil || updated.Version != 2 {
		t.Fatal("site update failed", e)
	}
	_, e = f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: "stale"}, 1)
	requireError(t, e, ErrConflict)
	_, e = f.s.CreateAgent(f.alice, "alpha", site.ID, AgentInput{Title: "stale", ParentVersion: 1})
	requireError(t, e, ErrConflict)
	changed, e := f.s.UpdateAgent(f.alice, "alpha", agent.ID, AgentInput{Title: "Disabled", Enabled: false}, 1)
	if e != nil || changed.Version != 2 || changed.Generation != 2 {
		t.Fatal("agent update failed", e)
	}
	changedApp, e := f.s.UpdateApplication(f.alice, "alpha", app.ID, appInput(updated, "other.example"), 1)
	if e != nil || changedApp.Version != 2 {
		t.Fatal("app update failed", e)
	}
	requireError(t, f.s.DeleteApplication(f.alice, "alpha", app.ID, 1), ErrConflict)
	if e = f.s.DeleteApplication(f.alice, "alpha", app.ID, 2); e != nil {
		t.Fatal(e)
	}
	if e = f.s.DeleteAgent(f.alice, "alpha", agent.ID, 2); e != nil {
		t.Fatal(e)
	}
	if e = f.s.DeleteSite(f.alice, "alpha", site.ID, 2); e != nil {
		t.Fatal(e)
	}
	_, e = f.s.GetSite(f.alice, "alpha", site.ID)
	requireError(t, e, ErrNotFound)
	var count int64
	f.db.Model(&Site{}).Where("id = ? AND deleted = ?", site.ID, true).Count(&count)
	if count != 1 {
		t.Fatal("soft deleted data missing")
	}
}
func TestServiceAuditFailureRollsBackAndDoesNotCancel(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	// Successful target creation already emitted its site safety invalidation.
	beforeChanges := len(f.changes)
	beforeSite, _ := f.s.GetSite(f.alice, "alpha", site.ID)
	if e := f.db.Migrator().DropTable(&audit.Event{}); e != nil {
		t.Fatal(e)
	}
	_, e := f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: "rollback", Enabled: false}, 1)
	if e == nil {
		t.Fatal("audit failure accepted")
	}
	_, e = f.s.UpdateAgent(f.alice, "alpha", agent.ID, AgentInput{Title: "rollback", Enabled: false}, 1)
	if e == nil {
		t.Fatal("agent audit failure accepted")
	}
	_, e = f.s.UpdateApplication(f.alice, "alpha", app.ID, appInput(site, "other.example"), 1)
	if e == nil {
		t.Fatal("app audit failure accepted")
	}
	_, e = f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	if e == nil {
		t.Fatal("credential audit failure accepted")
	}
	if e = f.s.DeleteAgent(f.alice, "alpha", agent.ID, 1); e == nil {
		t.Fatal("delete audit failure accepted")
	}
	if _, e = f.s.CreateSite(f.alice, "alpha", SiteInput{Title: "rollback", Enabled: true}); e == nil {
		t.Fatal("create audit failure accepted")
	}
	persisted, e := f.s.GetAgent(f.alice, "alpha", agent.ID)
	if e != nil || persisted.Version != 1 || persisted.Generation != 1 || !persisted.Enabled {
		t.Fatal("mutation survived rollback")
	}
	var n int64
	f.db.Model(&enrollment{}).Count(&n)
	afterSite, _ := f.s.GetSite(f.alice, "alpha", site.ID)
	if n != 0 || len(f.changes) != beforeChanges || afterSite.SafetyRevision != beforeSite.SafetyRevision {
		t.Fatal("failed transaction emitted material or teardown")
	}
}
func TestServiceEnrollmentMachineBindingRotationAndRevocation(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	if _, e := f.s.AuthenticateAgent(context.Background(), "invalid"); !errors.Is(e, ErrDeviceAuthentication) {
		t.Fatal("invalid machine accepted")
	}
	material, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	if e != nil || material.Token == "" || material.Generation != 2 || material.Version != 2 {
		t.Fatal("enrollment issuance failed", e)
	}
	for _, bad := range []struct{ tenant, site, agent string }{{"beta", site.ID, agent.ID}, {"alpha", uuid.NewString(), agent.ID}, {"alpha", site.ID, uuid.NewString()}} {
		_, e = f.s.RegisterAgent(context.Background(), bad.tenant, bad.site, bad.agent, material.Token)
		requireError(t, e, ErrDeviceAuthentication)
	}
	credential, e := f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token)
	if e != nil || credential.Secret == "" {
		t.Fatal("registration failed", e)
	}
	_, e = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token)
	requireError(t, e, ErrDeviceAuthentication)
	machine, e := f.s.AuthenticateAgent(context.Background(), credential.Secret)
	if e != nil || machine.TenantID != "alpha" || machine.SiteID != site.ID || machine.Generation != 2 {
		t.Fatal("machine binding wrong", e)
	}
	_, e = f.s.ListSites(context.Background(), "alpha", 10, 0)
	requireError(t, e, identity.ErrUnauthenticated)
	persisted, e := f.s.GetAgent(f.alice, "alpha", agent.ID)
	if e != nil || persisted.Version != 3 {
		t.Fatal("registration did not version agent")
	}
	encoded, e := json.Marshal(persisted)
	if e != nil || strings.Contains(string(encoded), credential.Secret) || strings.Contains(string(encoded), persisted.CredentialHash) {
		t.Fatal("read serialization leaked credential")
	}
	next, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 3)
	if e != nil || next.Generation != 3 {
		t.Fatal("rotation failed", e)
	}
	_, e = f.s.AuthenticateAgent(context.Background(), credential.Secret)
	requireError(t, e, ErrDeviceAuthentication)
	fresh, e := f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, next.Token)
	if e != nil {
		t.Fatal("new generation rejected", e)
	}
	if e = f.s.RevokeAgent(f.alice, "alpha", agent.ID, 5); e != nil {
		t.Fatal(e)
	}
	_, e = f.s.AuthenticateAgent(context.Background(), fresh.Secret)
	requireError(t, e, ErrDeviceAuthentication)
}
func TestServiceEnrollmentExpiryDisabledAndAuditFailure(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	m, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&enrollment{}).Where("agent_id = ?", agent.ID).Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; e != nil {
		t.Fatal(e)
	}
	var expired enrollment
	if e = f.db.Where("agent_id = ?", agent.ID).Take(&expired).Error; e != nil || !expired.ExpiresAt.Before(time.Now().UTC()) {
		t.Fatal("expiry fixture did not persist a past UTC timestamp")
	}
	_, e = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, m.Token)
	requireError(t, e, ErrDeviceAuthentication)
	m, e = f.s.RotateAgent(f.alice, "alpha", agent.ID, 2)
	if e != nil {
		t.Fatal(e)
	}
	for _, model := range []any{&Site{}, &Agent{}} {
		id := site.ID
		if _, ok := model.(*Agent); ok {
			id = agent.ID
		}
		if e = f.db.Model(model).Where("id = ?", id).Update("enabled", false).Error; e != nil {
			t.Fatal(e)
		}
		_, e = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, m.Token)
		requireError(t, e, ErrDeviceAuthentication)
		if e = f.db.Model(model).Where("id = ?", id).Update("enabled", true).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e = f.db.Migrator().DropTable(&audit.Event{}); e != nil {
		t.Fatal(e)
	}
	_, e = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, m.Token)
	if e == nil {
		t.Fatal("register audit failure accepted")
	}
	var en enrollment
	if e = f.db.Where("token_hash = ?", tokenHash("enrollment", m.Token)).Take(&en).Error; e != nil || en.Consumed {
		t.Fatal("audit failure consumed token")
	}
	var saved Agent
	f.db.Where("id = ?", agent.ID).Take(&saved)
	if saved.CredentialHash != "" || saved.Version != 3 {
		t.Fatal("audit failure persisted credential")
	}
}

// A real competing SQL writer runs after commit but before the service returns.
// The response must remain the row authorized and written by that transaction.
func TestServiceMutationResponseUsesSingleDecisionDespitePostcommitChanges(t *testing.T) {
	for _, resource := range []string{"sites", "agents", "applications"} {
		t.Run(resource, func(t *testing.T) {
			f := setupService(t)
			site := createSite(t, f, f.alice, "alpha")
			id := site.ID
			if resource == "agents" {
				id = createAgent(t, f, f.alice, site).ID
			}
			if resource == "applications" {
				id = createApp(t, f, f.alice, site, "edge.example").ID
			}
			var snapshots atomic.Int32
			hook := "tunnel:test-response-snapshot"
			if e := f.db.Callback().Row().After("gorm:row").Register(hook, func(tx *gorm.DB) {
				if strings.Contains(tx.Statement.SQL.String(), "SELECT a.live") {
					snapshots.Add(1)
				}
			}); e != nil {
				t.Fatal(e)
			}
			defer f.db.Callback().Row().Remove(hook)
			committed := make(chan struct{})
			competitorDone := make(chan error, 1)
			go func() {
				<-committed
				e := f.db.Table(resourceTable(resource)).Where("id = ?", id).Updates(map[string]any{"title": "competing writer", "version": 3}).Error
				if e == nil {
					e = f.db.Table("starter_role_permissions").Where("role_id = ? AND permission_key = ?", f.roles["alpha"], "tunnel."+resource+".read").Delete(&identitystore.Permission{}).Error
				}
				competitorDone <- e
			}()
			f.s.options.OnChange = func(c Change) {
				if c.ID != id || c.Version != 1 {
					t.Error("postcommit cancellation does not identify old resource version")
				}
				close(committed)
				if e := <-competitorDone; e != nil {
					t.Error("competing SQL failed")
				}
			}
			var response Record
			var e error
			switch resource {
			case "sites":
				var r Site
				r, e = f.s.UpdateSite(f.alice, "alpha", id, SiteInput{Title: "my mutation", Enabled: true}, 1)
				response = r.Record
			case "agents":
				var r Agent
				r, e = f.s.UpdateAgent(f.alice, "alpha", id, AgentInput{Title: "my mutation", Enabled: true}, 1)
				response = r.Record
			case "applications":
				var r Application
				input := appInput(site, "edge.example")
				input.Title = "my mutation"
				r, e = f.s.UpdateApplication(f.alice, "alpha", id, input, 1)
				response = r.Record
			}
			if e != nil || response.Title != "my mutation" || response.Version != 2 {
				t.Fatal("mutation response escaped its transaction/Decision")
			}
			if snapshots.Load() != 1 {
				t.Fatal("mutation and response used multiple authorization snapshots")
			}
			var persisted Record
			if e = f.db.Table(resourceTable(resource)).Where("id = ?", id).Take(&persisted).Error; e != nil || persisted.Title != "competing writer" || persisted.Version != 3 {
				t.Fatal("postcommit SQL barrier did not execute")
			}
		})
	}
}

func TestSiteSelectorsNarrowParentChildScopeBeforePagination(t *testing.T) {
	f := setupService(t)
	own := createSite(t, f, f.alice, "alpha")
	peer := createSite(t, f, f.bob, "alpha")
	agent := createAgent(t, f, f.alice, own)
	createAgent(t, f, f.bob, peer)
	app := createApp(t, f, f.alice, own, "edge.example")
	createApp(t, f, f.bob, peer, "other.example")
	agents, e := f.s.ListSiteAgents(f.alice, "alpha", own.ID, 1, 0)
	if e != nil || len(agents) != 1 || agents[0].ID != agent.ID {
		t.Fatal("authorized site agent query failed")
	}
	agents, e = f.s.ListSiteAgents(f.alice, "alpha", peer.ID, 1, 0)
	if e != nil || len(agents) != 0 {
		t.Fatal("foreign parent agent selector widened scope")
	}
	apps, e := f.s.ListSiteApplications(f.alice, "alpha", own.ID, 1, 0)
	if e != nil || len(apps) != 1 || apps[0].ID != app.ID {
		t.Fatal("authorized site app query failed")
	}
	apps, e = f.s.ListSiteApplications(f.alice, "alpha", peer.ID, 1, 0)
	if e != nil || len(apps) != 0 {
		t.Fatal("foreign parent app selector widened scope")
	}
}
