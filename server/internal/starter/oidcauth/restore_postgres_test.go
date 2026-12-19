package oidcauth

// Dedicated recovery oracle. This is real whole PostgreSQL dump/restore with a
// controlled signed OIDC provider; the real Keycloak/bridge cases are separate.
import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/providers"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type restoreDataset struct {
	ContainerID, DatasetID, AllocationID, ManagerID, Task, OwnerDSN, AppDSN, InstanceID string
	Passwords                                                                           struct{ Owner string }
}
type restoreContext struct {
	Source, Target                                    restoreDataset
	Directory, Starterctl                             string
	SourceCommit, BuildID, SourceHash, StarterdSHA256 string
}

func restoreRequire(t *testing.T, err error, phase string) {
	t.Helper()
	if err != nil {
		t.Fatal("recovery phase failed: " + phase)
	}
}

// TempDir's numbered leaf follows the process umask. Credential parents must
// be explicitly private even when tests run under the ordinary CI umask.
func restorePrivateDirectory(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	restoreRequire(t, os.Chmod(directory, 0700), "private recovery directory mode")
	info, err := os.Lstat(directory)
	restoreRequire(t, err, "private recovery directory identity")
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
		t.Fatal("recovery directory is not private")
	}
	return directory
}

func restoreDB(t *testing.T, d restoreDataset) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(postgres.Open(d.OwnerDSN), &gorm.Config{Logger: logger.Discard})
	restoreRequire(t, e, "open dedicated database")
	pool, e := db.DB()
	restoreRequire(t, e, "database pool")
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { pool.Close() })
	return db
}
func restoreOwned(t *testing.T, d restoreDataset) {
	t.Helper()
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(d.ContainerID) {
		t.Fatal("invalid recovery container ID")
	}
	raw, e := exec.Command("docker", "inspect", d.ContainerID).Output()
	restoreRequire(t, e, "inspect dedicated container")
	var rows []struct {
		ID         string `json:"Id"`
		Config     struct{ Labels map[string]string }
		HostConfig struct {
			NetworkMode string
			Privileged  bool
		}
		State struct{ Running bool }
	}
	restoreRequire(t, json.Unmarshal(raw, &rows), "inspect shape")
	if len(rows) != 1 || rows[0].ID != d.ContainerID || !rows[0].State.Running || rows[0].HostConfig.Privileged || rows[0].HostConfig.NetworkMode == "host" {
		t.Fatal("unsafe dedicated restore container")
	}
	labels := rows[0].Config.Labels
	for k, v := range map[string]string{"task": d.Task, "purpose": "tunnel-restore-dataset", "starter.dataset": d.DatasetID, "starter.allocation": d.AllocationID, "starter.manager": d.ManagerID} {
		if v == "" || labels[k] != v {
			t.Fatal("recovery container ownership mismatch")
		}
	}
}
func restoreCommand(t *testing.T, c restoreContext, d restoreDataset, name string, input []byte, args ...string) []byte {
	t.Helper()
	restoreOwned(t, d)
	cmd := exec.Command("docker", append([]string{"exec", "-i", "-e", "PGPASSWORD", d.ContainerID, name, "-h", "127.0.0.1", "-U", "owner", "-d", "business"}, args...)...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+d.Passwords.Owner)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, e := cmd.Output()
	restoreRequire(t, os.WriteFile(filepath.Join(c.Directory, name+"-"+uuid.NewString()+".log"), stderr.Bytes(), 0600), "private command evidence")
	restoreRequire(t, e, "owned "+name)
	return raw
}
func restoreRows(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	var names []string
	restoreRequire(t, db.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&names).Error, "whole table inventory")
	required := []string{"starter_v2_schema_migrations", "starter_projects", "starter_workorders", "starter_customers", "starter_customer_imports", "starter_attachments", "starter_attachment_blobs", "starter_attachment_imports", "starter_audit_events", "starter_accounts", "starter_password_credentials", "starter_tenants", "starter_tenant_members", "starter_roles", "starter_role_permissions", "starter_platform_assignments", "starter_tenant_assignments", "starter_oidc_providers", "starter_oidc_provider_checks", "starter_external_identities", "starter_sessions", "starter_oidc_flows", "starter_oidc_logout_states", "starter_identity_audit_events", "starter_identity_settings", "starter_tunnel_sites", "starter_tunnel_agents", "starter_tunnel_applications", "starter_tunnel_enrollments", "starter_tunnel_tickets", "starter_tunnel_sessions", "starter_tunnel_logout_pending", "starter_tunnel_entries", "starter_tunnel_setups", "starter_tunnel_agent_approvals", "starter_tunnel_health_profiles", "starter_tunnel_health_delegations", "starter_tunnel_health_samples", "starter_tunnel_health_capacity", "starter_tunnel_agent_catalog"}
	for _, expected := range required {
		found := false
		for _, name := range names {
			if name == expected {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("whole database inventory missing required store")
		}
	}
	out := map[string]string{}
	for _, name := range names {
		if !regexp.MustCompile(`^[a-z0-9_]+$`).MatchString(name) {
			t.Fatal("unsafe table name")
		}
		var raw string
		restoreRequire(t, db.Raw(`SELECT coalesce(json_agg(r ORDER BY row_to_json(r)::text)::text,'[]') FROM (SELECT * FROM "`+name+`") r`).Scan(&raw).Error, "whole row digest")
		sum := sha256.Sum256([]byte(raw))
		out[name] = hex.EncodeToString(sum[:])
	}
	return out
}
func restoreCertificate(t *testing.T) (tls.Certificate, []byte, *x509.CertPool) {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	restoreRequire(t, e, "test TLS key")
	template := &x509.Certificate{SerialNumber: big.NewInt(23), Subject: pkix.Name{CommonName: "recovery-protocol-fixture"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	restoreRequire(t, e, "test TLS certificate")
	parsed, e := x509.ParseCertificate(der)
	restoreRequire(t, e, "test TLS parse")
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), roots
}

// Use the actual release binary for opaque-local/default-off checks, avoiding a
// test-only copy of production authentication. Every owned child is stopped and
// joined before dump/reset; its database is never a production target.
func restoreDefaultOff(t *testing.T, c restoreContext, d restoreDataset, origin string, tokens map[string]int) {
	t.Helper()
	address := strings.TrimPrefix(origin, "http://")
	log, e := os.OpenFile(filepath.Join(c.Directory, "default-off-"+uuid.NewString()+".log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	restoreRequire(t, e, "private default-off log")
	defer log.Close()
	binary := filepath.Join(filepath.Dir(c.Starterctl), "starterd")
	bytes, e := os.ReadFile(binary)
	restoreRequire(t, e, "release starterd hash")
	if fmt.Sprintf("%x", sha256.Sum256(bytes)) != c.StarterdSHA256 {
		t.Fatal("actual starterd differs from immutable manifest")
	}
	cmd := exec.Command(binary)
	env := []string{}
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "STARTER_") {
			env = append(env, value)
		}
	}
	cmd.Env = append(env, "STARTER_LISTEN="+address, "STARTER_PUBLIC_URL="+origin, "STARTER_DATABASE_DSN="+d.AppDSN, "STARTER_OBSERVE_TOKEN="+uuid.NewString(), "STARTER_LOOPBACK_TEST=1", "STARTER_PREVIEW_INSTANCE="+d.InstanceID)
	cmd.Stdout = log
	cmd.Stderr = log
	restoreRequire(t, cmd.Start(), "default-off starterd start")
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		restoreRequire(t, cmd.Process.Signal(syscall.SIGTERM), "default-off SIGTERM")
		select {
		case e := <-done:
			restoreRequire(t, e, "default-off joined exit")
		case <-time.After(10 * time.Second):
			t.Error("default-off owned process did not stop")
		}
	}()
	client := &http.Client{Timeout: time.Second}
	ready := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		response, e := client.Get(origin + "/readyz")
		if e == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("default-off starterd readiness failed")
	}
	for token, want := range tokens {
		request, e := http.NewRequest("GET", origin+"/api/starter/me", nil)
		restoreRequire(t, e, "default-off request")
		request.Header.Set("x-token", token)
		response, e := client.Do(request)
		restoreRequire(t, e, "default-off real opaque local request")
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatal("default-off opaque local status differs from expected")
		}
		if want == 200 {
			metadataRequest, e := http.NewRequest("GET", origin+"/__starter/preview", nil)
			restoreRequire(t, e, "actual metadata request")
			metadataRequest.Header.Set("x-token", token)
			metadataResponse, e := client.Do(metadataRequest)
			restoreRequire(t, e, "actual process metadata")
			var metadata struct{ Revision, BuildID, SourceHash, InstanceID string }
			decode := json.NewDecoder(metadataResponse.Body).Decode(&metadata)
			metadataResponse.Body.Close()
			restoreRequire(t, decode, "process metadata JSON")
			if metadataResponse.StatusCode != 200 || metadata.Revision != c.SourceCommit || metadata.BuildID != c.BuildID || metadata.SourceHash != c.SourceHash || metadata.InstanceID != d.InstanceID {
				t.Fatal("actual recovery process Source/Build mismatch")
			}
		}
	}
	response, e := client.Get(origin + "/api/starter/tunnel/agent/connect")
	restoreRequire(t, e, "default-off machine route")
	response.Body.Close()
	if response.StatusCode != 404 {
		t.Fatal("disabled tunnel entry registered")
	}
}

func TestDedicatedPostgresWholeRestoreQuarantinesTrust(t *testing.T) {
	path := os.Getenv("STARTER_TEST_TUNNEL_RESTORE_CONTEXT")
	if path == "" {
		t.Skip("independent recovery Dataset context required")
	}
	raw, e := os.ReadFile(path)
	restoreRequire(t, e, "private context")
	var c restoreContext
	restoreRequire(t, json.Unmarshal(raw, &c), "context decode")
	if c.Source.ContainerID == c.Target.ContainerID || c.Source.DatasetID == c.Target.DatasetID || c.Source.AllocationID == c.Target.AllocationID {
		t.Fatal("restore must use independent containers and datasets")
	}
	restoreOwned(t, c.Source)
	restoreOwned(t, c.Target)
	source, target := restoreDB(t, c.Source), restoreDB(t, c.Target)
	ctx := context.Background()
	restoreRequire(t, migrate.Check(ctx, source), "source schema")
	restoreRequire(t, migrate.Check(ctx, target), "empty target schema")
	grants, e := os.ReadFile(filepath.Join(filepath.Dir(c.Starterctl), "tunnel-grants.sql"))
	restoreRequire(t, e, "release finite tunnel grants")
	restoreCommand(t, c, c.Source, "psql", grants, "-X", "-v", "ON_ERROR_STOP=1", "-v", "app_role=app")
	f := setupDatabase(t, source, []string{"openid", "profile", "email", "offline_access"}, false, false)
	first := f.login(0)
	principalRow := f.row(first.Token)
	uid := principalRow.AccountID
	p := identity.GVA(uid)
	human := identity.WithPrincipal(ctx, p)
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, tunnel.Spec)
	_, e = testfixture.Bootstrap(ctx, source, catalog, "alpha", []testfixture.MemberInput{{Subject: p.Subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{p.Subject})
	restoreRequire(t, e, "approved namespace after bare JIT")
	type withdrawal struct{ Kind, Subject, Tenant, Role string }
	policy := []withdrawal{}
	for _, kind := range []string{"role", "membership", "account", "binding"} {
		subject := "gva:" + uuid.NewString()
		if kind == "binding" {
			signed := f.login(1)
			subject = "gva:" + f.row(signed.Token).AccountID
			// Explicit independent local login path permits an approved unlink
			// without stranding this governed fixture account.
			var initialized identitystore.PasswordCredential
			restoreRequire(t, source.Where("account_id=?", f.platform.ID).Take(&initialized).Error, "fixture local hash")
			username := "withdrawal.local"
			restoreRequire(t, source.Create(&identitystore.PasswordCredential{AccountID: strings.TrimPrefix(subject, "gva:"), Username: &username, PasswordHash: initialized.PasswordHash, Version: 1, ChangedAt: identitystore.Now()}).Error, "explicit independent local fixture credential")

		} else {
			restoreRequire(t, testfixture.Account(ctx, source, subject), "withdrawn fixture account")
		}
		tenant := "withdrawn-" + kind
		plan, e := testfixture.Bootstrap(ctx, source, catalog, tenant, []testfixture.MemberInput{{Subject: subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{subject})
		restoreRequire(t, e, "withdrawn fixture authorization")
		policy = append(policy, withdrawal{kind, subject, tenant, plan.DataRole})
	}
	policyRaw, e := json.Marshal(policy)
	restoreRequire(t, e, "approved policy serialization")
	policySHA := sha256.Sum256(policyRaw)
	restoreRequire(t, os.WriteFile(filepath.Join(c.Directory, "independently-approved-withdrawals.json"), policyRaw, 0600), "approved policy evidence")
	reconcile := func(db *gorm.DB) {
		for _, w := range policy {
			switch w.Kind {
			case "role":
				restoreRequire(t, testfixture.BindRole(ctx, db, catalog, w.Tenant, w.Subject, w.Role, false), "approved role withdrawal")
			case "membership":
				var member identitystore.Member
				restoreRequire(t, db.Where("tenant_id=? AND account_id=?", w.Tenant, strings.TrimPrefix(w.Subject, "gva:")).Take(&member).Error, "approved member version")
				var owner string
				restoreRequire(t, db.Raw(`SELECT m.account_id FROM starter_tenant_members m JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=m.tenant_id JOIN starter_roles r ON r.id=x.role_id AND r.builtin_key='tenant_owner' WHERE m.tenant_id=? ORDER BY m.id LIMIT 1`, w.Tenant).Scan(&owner).Error, "approved tenant owner")
				_, e := identityadmin.New(db, catalog, "mixed", true).SetMember(testfixture.Actor("gva:"+owner), w.Tenant, member.ID, identityadmin.MemberStateInput{Enabled: false, Version: member.Version, AssignmentVersion: member.AssignmentVersion, Reason: "independently approved recovery withdrawal"}, false)
				restoreRequire(t, e, "approved membership withdrawal")
			case "account":
				var account identitystore.Account
				restoreRequire(t, db.Where("id=?", strings.TrimPrefix(w.Subject, "gva:")).Take(&account).Error, "approved account version")
				_, e := identityadmin.New(db, catalog, "mixed", true).SetAccountEnabled(f.ctx, account.ID, identityadmin.AccountStateInput{Enabled: false, Version: account.Version, Reason: "independently approved recovery withdrawal"})
				restoreRequire(t, e, "approved account withdrawal")
			case "binding":
				var external identitystore.ExternalIdentity
				var account identitystore.Account
				restoreRequire(t, db.Where("provider_id=?", f.rows[1].ID).Take(&external).Error, "approved exact identity version")
				restoreRequire(t, db.Where("id=?", strings.TrimPrefix(w.Subject, "gva:")).Take(&account).Error, "approved identity account version")
				restoreRequire(t, identityadmin.New(db, catalog, "mixed", true).Unlink(f.ctx, account.ID, external.ID, identityadmin.UnlinkInput{Version: external.Version, AccountVersion: account.Version, Reason: "independently approved recovery withdrawal"}), "approved exact identity withdrawal")

			}
		}
	}
	auth := func(db *gorm.DB, control bool) *Service {
		admin := identityadmin.New(db, catalog, "mixed", true)
		vault, e := identitystore.NewVault([]byte(strings.Repeat("o", identitystore.EncryptionKeyBytes)))
		restoreRequire(t, e, "preserved provider vault")
		ps, e := providers.New(admin, vault, oidchttp.Policy{Development: true})
		restoreRequire(t, e, "provider assembly")
		result, e := New(Options{Admin: admin, Providers: ps, Vault: vault, Mode: "mixed", PublicBaseURL: appBase, ControlPlane: control})
		restoreRequire(t, e, "canonical OIDC assembly")
		return result
	}
	login := func(s *Service, index int) CallbackResult {
		start, e := s.Start(ctx, f.rows[index].ID, "login", "")
		restoreRequire(t, e, "start canonical flow")
		code := f.code(start, index)
		result, e := s.Callback(ctx, f.rows[index].ID, start.State, start.State, code)
		restoreRequire(t, e, "real signed canonical login")
		return result
	}
	standard, control := auth(source, false), auth(source, true)
	oldSessions := []CallbackResult{login(standard, 0), login(control, 0)}
	type pendingFlow struct{ state, code string }
	pending := []pendingFlow{}
	for _, s := range []*Service{standard, control} {
		start, e := s.Start(ctx, f.rows[0].ID, "login", "")
		restoreRequire(t, e, "pending canonical flow")
		pending = append(pending, pendingFlow{start.State, f.code(start, 0)})
	}
	for i, s := range []*Service{standard, control} {
		_, _, e := s.Authenticate(ctx, oldSessions[i].Token)
		restoreRequire(t, e, "old session valid before backup")
	}
	_, handle, e := control.Authenticate(ctx, oldSessions[1].Token)
	restoreRequire(t, e, "trusted control reference")
	reference := tunnel.SessionReference{Kind: "oidc", Reference: handle.TokenHash, ExpiresAt: handle.AbsoluteExpiresAt}
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	console := "https://" + server.Listener.Addr().String()
	host := net.JoinHostPort("127.0.0.2", port)
	service := func(db *gorm.DB) *tunnel.Service {
		return tunnel.NewService(db, tunnel.ServiceOptions{ConsoleURL: console, AllowedHosts: []string{host}})
	}
	ts := service(source)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Recovery-Proof", "fresh-approved-WSS")
		io.WriteString(w, "restored application")
	}))
	defer upstream.Close()
	catalogue := tunnel.EntryCatalog{ConsoleURL: console, Entries: []tunnel.EntryDefinition{{ID: uuid.NewString(), PublicHost: host}}}
	entryPlan, e := tunnel.PlanEntries(ctx, source, catalogue)
	restoreRequire(t, e, "offline catalogue plan")
	_, e = tunnel.ApplyEntries(ctx, source, catalogue, entryPlan.SHA256, true)
	restoreRequire(t, e, "offline catalogue apply")
	setupInput := tunnel.SetupInput{RequestID: uuid.NewString(), EntryID: catalogue.Entries[0].ID, Title: "Retained app", TargetURL: upstream.URL}
	setup, e := ts.CreateSetup(human, "alpha", setupInput)
	restoreRequire(t, e, "durable application setup")
	site, agent, app := setup.Site, setup.Agent, setup.Application
	material, e := ts.RotateAgent(human, "alpha", agent.ID, agent.Version)
	restoreRequire(t, e, "original approval")
	credential, e := ts.RegisterAgent(ctx, "alpha", site.ID, agent.ID, material.Token)
	restoreRequire(t, e, "original registration")
	second, e := ts.CreateSite(human, "alpha", tunnel.SiteInput{Title: "Pending registration site", Enabled: true})
	restoreRequire(t, e, "pending site")
	pendingAgent, e := ts.CreateAgent(human, "alpha", second.ID, tunnel.AgentInput{Title: "Pending device", Enabled: true, ParentVersion: second.Version})
	restoreRequire(t, e, "pending device")
	oldEnrollment, e := ts.RotateAgent(human, "alpha", pendingAgent.ID, pendingAgent.Version)
	restoreRequire(t, e, "pending enrollment")
	launch, e := ts.Launch(human, "alpha", app.ID, app.Version, reference)
	restoreRequire(t, e, "gateway ticket")
	entry, e := tunnel.EntryToken(launch.EntryURL)
	restoreRequire(t, e, "entry token")
	gateway, e := ts.ConsumeEntry(human, entry, host)
	restoreRequire(t, e, "gateway cookie")
	unused, e := ts.Launch(human, "alpha", app.ID, app.Version, reference)
	restoreRequire(t, e, "unconsumed ticket")
	unusedToken, e := tunnel.EntryToken(unused.EntryURL)
	restoreRequire(t, e, "pending entry")
	f.localContext()
	oldLogin, e := f.local.Login(ctx, "platform", newPassword)
	restoreRequire(t, e, "original real opaque local login")
	oldLocal := oldLogin.Token
	localListener, e := net.Listen("tcp", "127.0.0.1:0")
	restoreRequire(t, e, "owned local loopback port")
	localOrigin := "http://" + localListener.Addr().String()
	restoreRequire(t, localListener.Close(), "local port reservation close")
	restoreDefaultOff(t, c, c.Source, localOrigin, map[string]int{oldLocal: 200})
	before := restoreRows(t, source)
	dump := restoreCommand(t, c, c.Source, "pg_dump", nil, "-Fc")
	restoreRequire(t, os.WriteFile(filepath.Join(c.Directory, "whole-backup.dump"), dump, 0600), "private backup")
	if !reflect.DeepEqual(before, restoreRows(t, source)) {
		t.Fatal("source mutated during backup")
	}
	// The source's post-backup truth deliberately diverges from its old backup.
	reconcile(source)
	restoreRequire(t, passwordauth.New(source, true).Logout(ctx, oldLocal), "post-backup local logout")
	restoreCommand(t, c, c.Target, "psql", []byte("DROP SCHEMA public CASCADE; CREATE SCHEMA public AUTHORIZATION owner;"), "-X", "-v", "ON_ERROR_STOP=1")
	restoreCommand(t, c, c.Target, "pg_restore", dump, "--single-transaction", "--exit-on-error", "--no-owner")
	after := restoreRows(t, target)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("whole restored table row digests differ")
	}
	restoreRequire(t, migrate.Check(ctx, target), "restored migration checksums")
	restoredStandard, restoredControl := auth(target, false), auth(target, true)
	restored := service(target)
	for i, s := range []*Service{restoredStandard, restoredControl} {
		_, _, e := s.Authenticate(ctx, oldSessions[i].Token)
		restoreRequire(t, e, "stale backup reproduces old BFF trust")
	}
	_, e = restored.AuthenticateAgent(ctx, credential.Secret)
	restoreRequire(t, e, "stale backup reproduces machine trust")
	// No restored deployment HTTP is started before quarantine and the
	// independently approved policy reconciliation have both completed.
	cmd := exec.Command(c.Starterctl, "tunnel-restore-reset", "-driver", "pgsql", "-ack-stopped")
	cmd.Env = append(os.Environ(), "STARTER_DATABASE_DSN="+c.Target.OwnerDSN)
	resetRaw, e := cmd.Output()
	restoreRequire(t, e, "actual release offline restore reset")
	restoreRequire(t, os.WriteFile(filepath.Join(c.Directory, "reset-report.json"), resetRaw, 0600), "private reset report")
	var reset struct{ Format string }
	restoreRequire(t, json.Unmarshal(resetRaw, &reset), "structured CLI result")
	if reset.Format != "starter-tunnel-restore-reset/v1" {
		t.Fatal("wrong reset command report")
	}
	for i, s := range []*Service{restoredStandard, restoredControl} {
		if _, _, e = s.Authenticate(ctx, oldSessions[i].Token); !errors.Is(e, ErrUnauthenticated) {
			t.Fatal("restored old BFF session accepted")
		}
		p := pending[i]
		if _, e = s.Callback(ctx, f.rows[0].ID, p.state, p.state, p.code); !errors.Is(e, ErrUnauthenticated) {
			t.Fatal("restored old OIDC flow accepted")
		}
	}
	if _, _, e = restoredControl.AuthenticateReference(ctx, handle.TokenHash); !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("old control handle accepted")
	}
	if _, e = restored.GatewayReference(ctx, gateway, host); e == nil {
		t.Fatal("old gateway session accepted")
	}
	if _, e = restored.ConsumeEntry(human, unusedToken, host); e == nil {
		t.Fatal("old entry ticket accepted")
	}
	if _, e = restored.AuthenticateAgent(ctx, credential.Secret); e == nil {
		t.Fatal("old machine credential accepted")
	}
	if _, e = restored.RegisterAgent(ctx, "alpha", second.ID, pendingAgent.ID, oldEnrollment.Token); e == nil {
		t.Fatal("old pending enrollment accepted")
	}

	// Quarantine deliberately leaves authorization untouched. Only this independent
	// approved policy may reapply post-backup withdrawals, before starting HTTP.
	for _, w := range policy {
		var n int64
		restoreRequire(t, target.Table("starter_accounts").Where("id=? AND enabled=TRUE", strings.TrimPrefix(w.Subject, "gva:")).Count(&n).Error, "stale account truth")
		if n != 1 {
			t.Fatal("backup did not expose stale account truth")
		}
	}
	reconcile(target)
	// Quarantine and independently approved withdrawals precede restored HTTP.
	freshLogin, e := passwordauth.New(target, true).Login(ctx, "platform", newPassword)
	restoreRequire(t, e, "fresh approved real opaque local login")
	freshLocal := freshLogin.Token
	restoreDefaultOff(t, c, c.Target, localOrigin, map[string]int{oldLocal: 401, freshLocal: 200})
	for _, w := range policy {
		switch w.Kind {
		case "role", "membership":
			_, e := access.NewGuard(target, tunnel.Spec).AuthorizeAll(identity.WithPrincipal(ctx, identity.GVA(strings.TrimPrefix(w.Subject, "gva:"))), w.Tenant, []string{"tunnel.sites.read"})
			if e == nil {
				t.Fatal("withdrawn authorization revived after recovery")
			}
		case "account":
			var count int64
			restoreRequire(t, target.Model(&identitystore.Account{}).Where("id=? AND enabled=TRUE", strings.TrimPrefix(w.Subject, "gva:")).Count(&count).Error, "withdrawn account check")
			if count != 0 {
				t.Fatal("withdrawn account revived")
			}
		case "binding":
			s := auth(target, false)
			start, e := s.Start(ctx, f.rows[1].ID, "login", "")
			restoreRequire(t, e, "withdrawn identity flow")
			code := f.code(start, 1)
			if _, e = s.Callback(ctx, f.rows[1].ID, start.State, start.State, code); !errors.Is(e, ErrUnauthenticated) {
				t.Fatal("withdrawn exact identity revived")
			}

		}
	}
	recoveredSetup, e := restored.CreateSetup(human, "alpha", setupInput)
	restoreRequire(t, e, "confirm restored setup without replay")
	if !recoveredSetup.Replayed || recoveredSetup.Setup.ID != setup.Setup.ID || recoveredSetup.Application.ID != app.ID {
		t.Fatal("restore lost durable setup confirmation")
	}
	retained, e := restored.GetApplication(human, "alpha", app.ID)
	restoreRequire(t, e, "retained topology read")
	if retained.TargetURL != app.TargetURL || retained.PublicHost != app.PublicHost || retained.SiteID != site.ID {
		t.Fatal("restore changed topology")
	}
	// pg_dump restored the explicitly installed finite app grants. The actual
	// enabled runtime and new mutations now use the minimum app role, not owner.
	appDataset := c.Target
	appDataset.OwnerDSN = appDataset.AppDSN
	appDB := restoreDB(t, appDataset)
	restored = service(appDB)
	restoredControl = auth(appDB, true)
	var runtimeRole string
	restoreRequire(t, appDB.Raw("SELECT current_user").Scan(&runtimeRole).Error, "minimum runtime role identity")
	if runtimeRole != "app" {
		t.Fatal("restored enabled runtime did not use app role")
	}
	freshCookie := login(restoredControl, 0)
	_, freshHandle, e := restoredControl.Authenticate(ctx, freshCookie.Token)
	restoreRequire(t, e, "fresh control login")
	freshReference := tunnel.SessionReference{Kind: "oidc", Reference: freshHandle.TokenHash, ExpiresAt: freshHandle.AbsoluteExpiresAt}
	cert, ca, roots := restoreCertificate(t)
	module, e := tunnel.NewModule(ctx, appDB, tunnel.ModuleOptions{Build: testfixture.AgentBuild(), ConsoleURL: console, ApplicationHosts: []string{host}, Capture: func(context.Context, *http.Request) (tunnel.SessionReference, error) { return freshReference, nil }, Verify: func(ctx context.Context, ref tunnel.SessionReference) (identity.Principal, error) {
		verified, _, e := restoredControl.AuthenticateReference(ctx, ref.Reference)
		if e != nil {
			return identity.Principal{}, e
		}
		return identity.FromContext(verified)
	}})
	restoreRequire(t, e, "restored module assembly")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if module.Close(ctx) != nil {
			t.Error("restored module failed to join")
		}
	})
	handler, e := module.Handler(http.NotFoundHandler())
	restoreRequire(t, e, "restored handler")
	server.Config.Handler = handler
	server.Config.ConnContext = tunnel.ConnectionContext
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	current, e := restored.GetAgent(human, "alpha", agent.ID)
	restoreRequire(t, e, "retained agent")
	fresh, e := restored.RotateAgent(human, "alpha", agent.ID, current.Version)
	restoreRequire(t, e, "explicit fresh credential approval")
	directory := restorePrivateDirectory(t)
	caPath := filepath.Join(directory, "ca.crt")
	restoreRequire(t, os.WriteFile(caPath, ca, 0600), "edge CA")
	materialPath := filepath.Join(directory, "enrollment.json")
	b, e := json.Marshal(fresh)
	restoreRequire(t, e, "fresh private material")
	restoreRequire(t, os.WriteFile(materialPath, b, 0600), "fresh enrollment file")
	address := strings.TrimPrefix(upstream.URL, "http://")
	targetHost, targetPort, _ := net.SplitHostPort(address)
	var targetNumeric int
	_, e = fmt.Sscan(targetPort, &targetNumeric)
	restoreRequire(t, e, "target port")
	cfg := edge.Config{ControlURL: console, CAFile: caPath, CredentialFile: filepath.Join(directory, "credential.json"), Rules: []edge.Rule{{CIDR: targetHost + "/32", Host: targetHost, Ports: []int{targetNumeric}}}}
	registration, registerErr := edge.RegisterObserved(ctx, cfg, materialPath)
	if registerErr != nil {
		observation, marshalErr := json.Marshal(registration)
		restoreRequire(t, marshalErr, "finite registration observation")
		t.Log("registration_observation=" + string(observation))
	}
	restoreRequire(t, registerErr, "fresh real HTTPS registration")
	edgeCtx, cancelEdge := context.WithCancel(ctx)
	done := make(chan error, 1)
	connected := make(chan struct{})
	var once sync.Once
	startupDeadline := time.Now().Add(5 * time.Second)
	go func() {
		done <- edge.RunObservedWithBuild(edgeCtx, cfg, testfixture.AgentBuild(), func(event edge.StatusEvent) {
			if event.Status == "connected" {
				once.Do(func() { close(connected) })
			}
		})
	}()
	t.Cleanup(func() {
		cancelEdge()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("restored edge did not join")
		}
	})
	select {
	case <-connected:
	case <-time.After(time.Until(startupDeadline)):
		t.Fatal("fresh restored WSS did not connect")
	}
	// Management uses the canonical human context obtained by the real local
	// authentication above. Wait for controller publication via read-only status,
	// then perform ONE explicit versioned verify (never replay a mutation).
	management := gin.New()
	routecontract.Register(management.Group("/api/starter"), module.ManagementRoutes())
	statusPath := "/api/starter/tenants/alpha/tunnel/agents/" + agent.ID + "/status"
	var status struct {
		Data tunnel.AgentStatus `json:"data"`
	}
	for {
		request := httptest.NewRequest("GET", statusPath, nil).WithContext(human)
		response := httptest.NewRecorder()
		management.ServeHTTP(response, request)
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &status) != nil {
			t.Fatal("restored status unreadable")
		}
		if status.Data.Online {
			break
		}
		if time.Now().After(startupDeadline) {
			t.Fatal("restored controller did not publish WSS")
		}
		time.Sleep(time.Millisecond)
	}
	verifyInput, _ := json.Marshal(tunnel.VerifyInput{AgentVersion: status.Data.AgentVersion, ApprovalVersion: status.Data.ApprovalVersion})
	verifyRequest := httptest.NewRequest("POST", strings.TrimSuffix(statusPath, "/status")+"/verify", bytes.NewReader(verifyInput)).WithContext(human)
	verifyResponse := httptest.NewRecorder()
	management.ServeHTTP(verifyResponse, verifyRequest)
	var verified struct {
		Data tunnel.VerificationResult `json:"data"`
	}
	if verifyResponse.Code != 200 || json.Unmarshal(verifyResponse.Body.Bytes(), &verified) != nil || verified.Data.State != "admitted" {
		t.Fatal("fresh restored configuration not explicitly admitted")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != host {
			return nil, errors.New("unreviewed recovery gateway")
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	freshLaunch, e := restored.Launch(human, "alpha", app.ID, app.Version, freshReference)
	restoreRequire(t, e, "fresh launch")
	response, e := client.Get(freshLaunch.EntryURL)
	restoreRequire(t, e, "fresh entry")
	response.Body.Close()
	cookies := response.Cookies()
	if response.StatusCode != 303 || len(cookies) != 1 {
		t.Fatal("fresh entry did not create gateway session")
	}
	req, e := http.NewRequest("GET", "https://"+host+"/", nil)
	restoreRequire(t, e, "fresh application request")
	req.AddCookie(cookies[0])
	response, e = client.Do(req)
	restoreRequire(t, e, "fresh WSS application access")
	body, e := io.ReadAll(response.Body)
	response.Body.Close()
	restoreRequire(t, e, "fresh response body")
	if response.StatusCode != 200 || string(body) != "restored application" || response.Header.Get("X-Recovery-Proof") != "fresh-approved-WSS" {
		t.Fatal("restored topology application not usable")
	}
	report := map[string]any{"format": "starter-tunnel-whole-restore/v1", "classification": "two independent PostgreSQL containers; real dump/restore and TLS/WSS; controlled signed OIDC, not Keycloak/isolation proof", "tables": len(before), "sourceRows": before, "restoredRows": after, "dumpSHA256": fmt.Sprintf("%x", sha256.Sum256(dump)), "policySHA256": hex.EncodeToString(policySHA[:]), "oldTrustRejected": []string{"standard session", "control session", "standard flow", "control flow", "control handle", "entry ticket", "gateway session", "machine credential", "pending enrollment", "opaque local session"}, "approvedWithdrawals": []string{"role binding", "membership", "account", "exact external identity"}, "freshApprovedRegistrationWSSHTTP": true, "enabledRuntimeRole": "app"}
	reportRaw, e := json.MarshalIndent(report, "", "  ")
	restoreRequire(t, e, "structured recovery result")
	restoreRequire(t, os.WriteFile(filepath.Join(c.Directory, "recovery.json"), reportRaw, 0600), "recovery evidence")
}
