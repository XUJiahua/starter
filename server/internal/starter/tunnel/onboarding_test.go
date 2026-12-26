package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func registerEntries(t *testing.T, f *serviceFixture) EntryCatalog {
	t.Helper()
	c := EntryCatalog{ConsoleURL: "https://console.example", Entries: []EntryDefinition{{ID: uuid.NewString(), PublicHost: "edge.example"}, {ID: uuid.NewString(), PublicHost: "other.example"}}}
	p, e := PlanEntries(context.Background(), f.db, c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ApplyEntries(context.Background(), f.db, c, p.SHA256, true); e != nil {
		t.Fatal(e)
	}
	return c
}
func setupInput(c EntryCatalog) SetupInput {
	return SetupInput{RequestID: uuid.NewString(), EntryID: c.Entries[0].ID, Title: "办公工单", TargetURL: "http://private.example:8080"}
}
func TestOnboardingConfirmationScopeAndEdit(t *testing.T) {
	f := setupService(t)
	c := registerEntries(t, f)
	input := setupInput(c)
	// Saving is independent of issuing materials, probing or opening traffic.
	for _, k := range []string{"tunnel.agents.credential", "tunnel.applications.probe", "tunnel.applications.connect"} {
		f.removePermission(t, k)
	}
	view, e := f.s.CreateSetup(f.alice, "alpha", input)
	if e != nil {
		t.Fatal(e)
	}
	if view.Application.EntryID == nil || view.Agent.Generation != 1 || view.Agent.CredentialHash != "" || view.Setup.Version != 1 {
		t.Fatal("invalid initial binding")
	}
	var n int64
	f.db.Model(&enrollment{}).Count(&n)
	if n != 0 {
		t.Fatal("save issued material")
	}
	again, e := f.s.CreateSetup(f.alice, "alpha", input)
	if e != nil || !again.Replayed || again.Setup.ID != view.Setup.ID {
		t.Fatal("lost response duplicated", e)
	}
	changed := input
	changed.TargetURL = "http://different.example:8080"
	_, e = f.s.CreateSetup(f.alice, "alpha", changed)
	requireError(t, e, ErrConflict)
	for _, ctx := range []context.Context{f.bob, context.Background()} {
		_, e = f.s.GetSetup(ctx, "alpha", view.Setup.ID, false)
		if e == nil {
			t.Fatal("foreign or anonymous setup visible")
		}
	}
	_, e = f.s.GetSetup(f.alice, "beta", view.Setup.ID, false)
	requireError(t, e, ErrNotFound)
	rows, e := f.s.ListSetups(f.bob, "alpha", 1, 0)
	if e != nil || len(rows) != 0 {
		t.Fatal("scope before pagination", e)
	}
	found, e := f.s.GetSetup(f.alice, "alpha", input.RequestID, true)
	if e != nil || found.Setup.ID != view.Setup.ID {
		t.Fatal("request recovery", e)
	}
	edit := SetupEdit{Version: 1, ApplicationVersion: 1, Title: "修改名称", TargetURL: "https://target.example:8443"}
	next, e := f.s.UpdateSetup(f.alice, "alpha", view.Setup.ID, edit)
	if e != nil || next.Application.Version != 2 || next.Setup.Version != 2 {
		t.Fatal("edit", e)
	}
	rows, e = f.s.ListSetups(f.alice, "alpha", 1, 0)
	if e != nil || len(rows) != 1 || rows[0].ApplicationTitle != edit.Title || rows[0].SiteTitle != view.Site.Title || rows[0].EntryID == nil || *rows[0].EntryID != input.EntryID {
		t.Fatal("recent setup must use current scoped titles and entry", e)
	}
	_, e = f.s.UpdateSetup(f.alice, "alpha", view.Setup.ID, edit)
	requireError(t, e, ErrConflict)
	again, e = f.s.CreateSetup(f.alice, "alpha", input)
	if e != nil || again.Application.TargetURL != edit.TargetURL {
		t.Fatal("confirmation replayed old write", e)
	}
	raw, _ := json.Marshal(again)
	if strings.Contains(string(raw), "credentialHash") || strings.Contains(string(raw), "inputHash") {
		t.Fatal("private state exposed")
	}
	f.removePermission(t, "tunnel.applications.update")
	_, e = f.s.UpdateSetup(f.alice, "alpha", view.Setup.ID, SetupEdit{Version: 2, ApplicationVersion: 2, Title: "denied", TargetURL: edit.TargetURL})
	requireError(t, e, ErrForbidden)
}
func TestOnboardingPermissionsAtomicRollbackAndReuse(t *testing.T) {
	t.Run("independent create dependency", func(t *testing.T) {
		f := setupService(t)
		c := registerEntries(t, f)
		f.removePermission(t, "tunnel.agents.create")
		_, e := f.s.CreateSetup(f.alice, "alpha", setupInput(c))
		requireError(t, e, ErrForbidden)
		var n int64
		f.db.Model(&Site{}).Count(&n)
		if n != 0 {
			t.Fatal("partial site")
		}
	})
	t.Run("audit rollback", func(t *testing.T) {
		f := setupService(t)
		c := registerEntries(t, f)
		if e := f.db.Migrator().DropTable(&audit.Event{}); e != nil {
			t.Fatal(e)
		}
		if _, e := f.s.CreateSetup(f.alice, "alpha", setupInput(c)); e == nil {
			t.Fatal("missing audit accepted")
		}
		for _, m := range []any{&Site{}, &Agent{}, &Application{}, &Setup{}} {
			var n int64
			f.db.Model(m).Count(&n)
			if n != 0 {
				t.Fatal("partial resource survived")
			}
		}
	})
	t.Run("reuse and changed parent", func(t *testing.T) {
		f := setupService(t)
		c := registerEntries(t, f)
		site := createSite(t, f, f.alice, "alpha")
		agent := createAgent(t, f, f.alice, site)
		input := setupInput(c)
		input.SiteID = site.ID
		input.ParentVersion = site.Version
		input.AgentID = agent.ID
		input.AgentVersion = agent.Version
		f.removePermission(t, "tunnel.sites.create")
		f.removePermission(t, "tunnel.agents.create")
		out, e := f.s.CreateSetup(f.alice, "alpha", input)
		if e != nil || out.Site.ID != site.ID || out.Agent.ID != agent.ID {
			t.Fatal("reuse required unrelated create", e)
		}
		input.RequestID = uuid.NewString()
		input.EntryID = c.Entries[1].ID
		input.ParentVersion++
		_, e = f.s.CreateSetup(f.alice, "alpha", input)
		requireError(t, e, ErrConflict)
	})
}
func TestOnboardingCompetingRequestsDoNotDuplicate(t *testing.T) {
	f := setupService(t)
	c := registerEntries(t, f)
	input := setupInput(c)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	start := make(chan struct{})
	peer := onboardingPeer(t, f)
	for i := 0; i < 2; i++ {
		service := f.s
		if i == 1 {
			service = peer
		}
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, e := service.CreateSetup(f.alice, "alpha", input); results <- e }()
	}
	close(start)
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatal("same actor confirmation failed", e)
		}
	}
	for _, m := range []any{&Site{}, &Agent{}, &Application{}, &Setup{}} {
		var n int64
		f.db.Model(m).Count(&n)
		if n != 1 {
			t.Fatal("duplicate resource")
		}
	}
}

// A second actual PG connection targets the same generated schema. Increasing
// testutil's single-connection pool would lose its connection-local search_path.
func onboardingPeer(t *testing.T, f *serviceFixture) *Service {
	t.Helper()
	if f.db.Dialector.Name() != "postgres" {
		return f.s
	}
	var schema string
	if e := f.db.Raw("SELECT current_schema()").Scan(&schema).Error; e != nil {
		t.Fatal(e)
	}
	u, e := url.Parse(os.Getenv("STARTER_TEST_POSTGRES_DSN"))
	if e != nil {
		t.Fatal("owned PG test DSN unavailable")
	}
	query := u.Query()
	query.Set("search_path", fmt.Sprintf("%q", schema))
	u.RawQuery = query.Encode()
	db, e := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	if e != nil {
		t.Fatal("owned PG peer connection unavailable")
	}
	pool, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	var first, second int
	if e = f.db.Raw("SELECT pg_backend_pid()").Scan(&first).Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Raw("SELECT pg_backend_pid()").Scan(&second).Error; e != nil || first == second {
		t.Fatal("competition did not use distinct PG connections", e)
	}
	return NewService(db, f.s.options)
}

func TestOnboardingDifferentOwnersCompeteForOneEntry(t *testing.T) {
	f := setupService(t)
	c := registerEntries(t, f)
	peer := onboardingPeer(t, f)
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, ctx := range []context.Context{f.alice, f.bob} {
		service := f.s
		if i == 1 {
			service = peer
		}
		go func() { <-start; _, e := service.CreateSetup(ctx, "alpha", setupInput(c)); results <- e }()
	}
	close(start)
	passed, conflicted := 0, 0
	for _, e := range []error{<-results, <-results} {
		if e == nil {
			passed++
		} else if errors.Is(e, ErrConflict) {
			conflicted++
		} else {
			t.Fatal("unclassified competing deployment failure", e)
		}
	}
	if passed != 1 || conflicted != 1 {
		t.Fatal("entry admitted more than one deployment")
	}
	for _, resource := range []any{&Site{}, &Agent{}, &Application{}, &Setup{}} {
		var count int64
		if e := f.db.Model(resource).Count(&count).Error; e != nil || count != 1 {
			t.Fatal("competing request left partial or duplicate resources", e)
		}
	}
}

func TestOnboardingEditAuditRollbackPreservesBothVersions(t *testing.T) {
	f := setupService(t)
	c := registerEntries(t, f)
	saved, e := f.s.CreateSetup(f.alice, "alpha", setupInput(c))
	if e != nil {
		t.Fatal(e)
	}
	beforeChanges := len(f.changes) // saved target already emitted its safety invalidation
	if e = f.db.Migrator().DropTable(&audit.Event{}); e != nil {
		t.Fatal(e)
	}
	_, e = f.s.UpdateSetup(f.alice, "alpha", saved.Setup.ID, SetupEdit{Title: "must rollback", TargetURL: "https://changed.example:8443", Version: saved.Setup.Version, ApplicationVersion: saved.Application.Version})
	if e == nil {
		t.Fatal("edit without transactional audit accepted")
	}
	current, e := f.s.GetSetup(f.alice, "alpha", saved.Setup.ID, false)
	if e != nil || current.Setup.Version != saved.Setup.Version || current.Application.Version != saved.Application.Version || current.Application.Title != saved.Application.Title || current.Application.TargetURL != saved.Application.TargetURL {
		t.Fatal("partial edit survived audit rollback", e)
	}
	if len(f.changes) != beforeChanges || current.Site.SafetyRevision != saved.Site.SafetyRevision {
		t.Fatal("failed edit invalidated live resources before commit")
	}
}

func TestOnboardingPostgresReadOnlyCatalogueRole(t *testing.T) {
	f := setupService(t)
	if f.db.Dialector.Name() != "postgres" {
		t.Skip("requires disposable PostgreSQL role fixture")
	}
	c := registerEntries(t, f)
	role := "onboarding_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var schema string
	if e := f.db.Raw("SELECT current_schema()").Scan(&schema).Error; e != nil {
		t.Fatal(e)
	}
	exec := func(query string) {
		t.Helper()
		if e := f.db.Exec(query).Error; e != nil {
			t.Fatal("owned role fixture setup failed", e)
		}
	}
	exec("CREATE ROLE " + role + " NOSUPERUSER NOINHERIT NOCREATEDB NOCREATEROLE")
	t.Cleanup(func() {
		for _, query := range []string{"DROP OWNED BY " + role, "DROP ROLE " + role} {
			if e := f.db.Exec(query).Error; e != nil {
				t.Error("owned role cleanup failed")
			}
		}
	})
	// Read-only identity/entry dependencies, business DML and audit INSERT.
	// These statements touch only this test's generated schema and role.
	exec(fmt.Sprintf("GRANT USAGE ON SCHEMA %q TO %s", schema, role))
	exec(fmt.Sprintf("GRANT SELECT ON ALL TABLES IN SCHEMA %q TO %s", schema, role))
	exec("GRANT INSERT,UPDATE ON starter_tunnel_sites,starter_tunnel_agents,starter_tunnel_applications,starter_tunnel_setups TO " + role)
	exec("GRANT INSERT ON starter_audit_events TO " + role)
	exec("GRANT EXECUTE ON FUNCTION " + quotaLockFunction + " TO " + role)
	// PostgreSQL SELECT FOR UPDATE needs UPDATE on at least one lock-row column.
	// The production runtime already has SELECT,UPDATE on this singleton; this
	// narrow fixture only needs its version column, never catalogue DML or DDL.
	exec("GRANT UPDATE(version) ON starter_identity_settings TO " + role)
	e := f.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL ROLE " + role).Error; e != nil {
			return e
		}
		var actor string
		if e := tx.Raw("SELECT current_user").Scan(&actor).Error; e != nil || actor != role {
			return fmt.Errorf("runtime test role not active")
		}

		var lockColumn, otherColumn bool
		if e := tx.Raw("SELECT has_column_privilege(current_user,'starter_identity_settings','version','UPDATE')").Scan(&lockColumn).Error; e != nil || !lockColumn {
			return fmt.Errorf("governance lock column privilege missing")
		}
		if e := tx.Raw("SELECT has_column_privilege(current_user,'starter_identity_settings','singleton','UPDATE')").Scan(&otherColumn).Error; e != nil || otherColumn {
			return fmt.Errorf("governance fixture lock grant expanded")
		}
		for _, privilege := range []string{"INSERT", "UPDATE", "DELETE"} {
			var allowed bool
			if e := tx.Raw("SELECT has_table_privilege(current_user,'starter_tunnel_entries',?)", privilege).Scan(&allowed).Error; e != nil || allowed {
				return fmt.Errorf("catalogue write privilege expanded")
			}
		}
		service := NewService(tx, f.s.options)
		_, e := service.CreateSetup(f.alice, "alpha", setupInput(c))
		return e
	})
	if e != nil {
		t.Fatal("read-only catalogue runtime could not save setup", e)
	}
}
func TestEntryCatalogueExplicitMappingAndRollback(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	c := EntryCatalog{ConsoleURL: "https://console.example", Entries: []EntryDefinition{{ID: uuid.NewString(), PublicHost: "edge.example"}}}
	_, e := PlanEntries(context.Background(), f.db, c)
	requireError(t, e, ErrConflict)
	c.Mappings = []EntryMapping{{ApplicationID: app.ID, ApplicationVersion: app.Version, EntryID: c.Entries[0].ID}}
	p, e := PlanEntries(context.Background(), f.db, c)
	if e != nil {
		t.Fatal(e)
	}
	_, e = ApplyEntries(context.Background(), f.db, c, p.SHA256, false)
	requireError(t, e, ErrInvalid)
	_, e = ApplyEntries(context.Background(), f.db, c, strings.Repeat("0", 64), true)
	requireError(t, e, ErrConflict)
	if e = f.db.Migrator().DropTable(&audit.Event{}); e != nil {
		t.Fatal(e)
	}
	if _, e = ApplyEntries(context.Background(), f.db, c, p.SHA256, true); e == nil {
		t.Fatal("catalogue ignored audit failure")
	}
	var entries int64
	f.db.Model(&Entry{}).Count(&entries)
	if entries != 0 {
		t.Fatal("catalogue rollback failed")
	}
	var saved Application
	f.db.Where("id=?", app.ID).Take(&saved)
	if saved.EntryID != nil || saved.Version != app.Version {
		t.Fatal("legacy mapping survived rollback")
	}
}
func TestEntryCataloguePreservesLegacyAndRevokesBinding(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	c := EntryCatalog{ConsoleURL: "https://console.example", Entries: []EntryDefinition{{ID: uuid.NewString(), PublicHost: "edge.example"}}, Mappings: []EntryMapping{{ApplicationID: app.ID, ApplicationVersion: app.Version}}}
	c.Mappings[0].EntryID = c.Entries[0].ID
	p, e := PlanEntries(context.Background(), f.db, c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ApplyEntries(context.Background(), f.db, c, p.SHA256, true); e != nil {
		t.Fatal(e)
	}
	saved, e := f.s.GetApplication(f.alice, "alpha", app.ID)
	if e != nil || saved.ID != app.ID || saved.OwnerID != app.OwnerID || saved.TenantID != app.TenantID || saved.TargetURL != app.TargetURL || saved.Enabled != app.Enabled || saved.EntryID == nil || saved.Version != app.Version+1 {
		t.Fatal("legacy identity/target changed", e)
	}
	// Exact original snapshot cannot be applied after a legitimate mapping.
	_, e = ApplyEntries(context.Background(), f.db, c, p.SHA256, true)
	requireError(t, e, ErrConflict)
	empty := EntryCatalog{ConsoleURL: c.ConsoleURL}
	p, e = PlanEntries(context.Background(), f.db, empty)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ApplyEntries(context.Background(), f.db, empty, p.SHA256, true); e != nil {
		t.Fatal(e)
	}
	_, e = f.s.ApplicationAccess(f.alice, "alpha", app.ID, "connect")
	requireError(t, e, ErrForbidden)
	_, e = f.s.UpdateApplication(f.alice, "alpha", app.ID, appInput(site, "other.example"), saved.Version)
	requireError(t, e, ErrConflict)
}

func TestApprovedCatalogCapacityMatchesGatewayAndRetainedHistory(t *testing.T) {
	f := setupService(t)
	c := EntryCatalog{ConsoleURL: "https://console.example"}
	makeBatch := func(n, count int) []string {
		c.Entries = nil
		hosts := make([]string, count)
		for i := range hosts {
			hosts[i] = fmt.Sprintf("host-%d-%d.example", n, i)
			c.Entries = append(c.Entries, EntryDefinition{ID: uuid.NewString(), PublicHost: hosts[i]})
		}
		return hosts
	}
	hosts := makeBatch(0, 65)
	if _, err := normalizeCatalog(c); !errors.Is(err, ErrInvalid) || !errors.Is(ValidateTopology(c.ConsoleURL, hosts), ErrInvalid) {
		t.Fatal("accepted an unpublishable catalogue")
	}
	for n := 0; n < 4; n++ {
		hosts = makeBatch(n, 64)
		if err := ValidateTopology(c.ConsoleURL, hosts); err != nil {
			t.Fatal(err)
		}
		plan, err := PlanEntries(t.Context(), f.db, c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ApplyEntries(t.Context(), f.db, c, plan.SHA256, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PlanEntries(t.Context(), f.db, c); err != nil {
		t.Fatal("current catalogue cannot be reused", err)
	}
	makeBatch(4, 1)
	if _, err := PlanEntries(t.Context(), f.db, c); !errors.Is(err, ErrCapacity) {
		t.Fatal("plan would exhaust the retained history", err)
	}
}
