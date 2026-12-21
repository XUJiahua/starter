package tunnel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/google/uuid"
)

func sharedFixture(t *testing.T) (*serviceFixture, *Module, Application) {
	t.Helper()
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	route := SharedRoute{Tenant: "alpha", SiteID: site.ID, TargetURL: "http://private.example:8080"}
	entry := EntryDefinition{ID: uuid.NewString(), PublicHost: "edge.example", Shared: &SharedProfile{ScriptSHA256: issuesScriptHash, Adapter: sharedProfile, Build: strings.Repeat("a", 64), Routes: []SharedRoute{route}}}
	catalog := EntryCatalog{ConsoleURL: f.s.options.ConsoleURL, Entries: []EntryDefinition{entry}}
	plan, err := PlanEntries(t.Context(), f.db, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyEntries(t.Context(), f.db, catalog, plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	if f.s.checkSharedEntries(t.Context(), nil) == nil {
		t.Fatal("DB alone enabled shared entry")
	}
	f.s.options.SharedEntryDigests = plan.SharedEntryDigests
	if err = f.s.checkSharedEntries(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	input := SetupInput{RequestID: uuid.NewString(), EntryID: entry.ID, Title: "Shared", SiteID: site.ID, ParentVersion: 1, TargetURL: route.TargetURL}
	wrong := input
	wrong.TargetURL = "http://other.example:8080"
	_, err = f.s.CreateSetup(f.alice, "alpha", wrong)
	requireError(t, err, ErrForbidden)
	_, err = f.s.CreateSetup(f.bob, "alpha", input)
	requireError(t, err, ErrNotFound)
	view, err := f.s.CreateSetup(f.alice, "alpha", input)
	if err != nil {
		t.Fatal(err)
	}
	input.RequestID = uuid.NewString()
	_, err = f.s.CreateSetup(f.alice, "alpha", input)
	requireError(t, err, ErrConflict)
	mat, err := f.s.RotateAgent(f.alice, "alpha", view.Agent.ID, view.Agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.RegisterAgent(t.Context(), "alpha", site.ID, view.Agent.ID, mat.Token); err != nil {
		t.Fatal(err)
	}
	agent, err := f.s.GetAgent(f.alice, "alpha", view.Agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	start, err := f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.commitApproval(f.alice, start, testConnectionHello(), func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	principal, _ := identity.FromContext(f.alice)
	m := &Module{service: f.s, options: ModuleOptions{SharedEntryDigests: plan.SharedEntryDigests, Verify: func(context.Context, SessionReference) (identity.Principal, error) { return principal, nil }}}
	t.Cleanup(func() {
		m.pages.drain()
		if err := m.pages.join(f.s); err != nil {
			t.Error(err)
		}
	})
	return f, m, view.Application
}

func TestSharedReservationsAuditAndDrain(t *testing.T) {
	f, m, app := sharedFixture(t)
	ref := fixtureReference()
	var last string
	enter := func() int {
		launch, err := f.s.Launch(f.alice, "alpha", app.ID, app.Version, ref)
		if err != nil {
			t.Fatal(err)
		}
		last = launchToken(t, launch)
		w := httptest.NewRecorder()
		m.entry(t.Context(), w, httptest.NewRequest("GET", launch.EntryURL, nil))
		return w.Code
	}
	for i := 0; i < 4; i++ {
		if enter() != 303 {
			t.Fatal("entry failed")
		}
	}
	if enter() != 429 {
		t.Fatal("per-source limit not applied")
	}
	if _, err := f.s.EntryReference(t.Context(), last, app.PublicHost); err != nil {
		t.Fatal("capacity consumed ticket")
	}
	m.pages.drain()
	if err := m.pages.join(f.s); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := f.db.Model(&gatewaySession{}).Count(&n).Error; err != nil || n != 0 || len(m.pages.pages) != 0 {
		t.Fatal("drain leaked grants")
	}
}
func TestSharedEntryRollbackAndCommitCancellation(t *testing.T) {
	for _, mode := range []string{"audit", "cancel", "drain"} {
		t.Run(mode, func(t *testing.T) {
			f, m, app := sharedFixture(t)
			launch, err := f.s.Launch(f.alice, "alpha", app.ID, app.Version, fixtureReference())
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if mode == "audit" {
				if err = f.db.Migrator().DropTable(&audit.Event{}); err != nil {
					t.Fatal(err)
				}
			} else {
				if f.db.Dialector.Name() != "postgres" {
					t.Skip("real PG commit boundary")
				}
				after := func() { cancel() }
				if mode == "drain" {
					after = m.pages.drain
				}
				f.s.db = approvalCommitBoundary(t, f.db, after)
			}
			w := httptest.NewRecorder()
			m.entry(ctx, w, httptest.NewRequest("GET", launch.EntryURL, nil))
			if w.Code == 303 || len(w.Result().Cookies()) != 0 || len(m.pages.pages) != 0 {
				t.Fatal("unpublished entry leaked")
			}
			var n int64
			if err = f.db.Model(&gatewaySession{}).Count(&n).Error; err != nil || n != 0 {
				t.Fatal("failed publication leaked quota")
			}
			var row ticket
			if err = f.db.Where("token_hash=?", tokenHash("entry", launchToken(t, launch))).Take(&row).Error; err != nil || row.Consumed != (mode != "audit") {
				t.Fatal("wrong ticket outcome")
			}
		})
	}
}
func TestSharedPageExpiryDoesNotWaitForDB(t *testing.T) {
	f, m, _ := sharedFixture(t)
	db, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	held, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	checkSharedExpiry(t, m)
}
func checkSharedExpiry(t *testing.T, m *Module) {
	t.Helper()
	p, err := m.pages.reserve(pageSource{})
	if err != nil {
		t.Fatal(err)
	}
	p.jar = map[string]http.Cookie{"issues_pre": {Value: "private"}}
	if err = m.pages.publish(t.Context(), p, "private", pageBinding{expires: time.Now().Add(100 * time.Millisecond)}); err != nil {
		t.Fatal(err)
	}
	runtimeEventually(t, time.Now().Add(time.Second), func() bool {
		m.pages.mu.Lock()
		defer m.pages.mu.Unlock()
		return len(m.pages.pages) == 0 && p.token == "" && p.jar == nil
	})
}

func TestSharedCatalogCannotReviveOldGrant(t *testing.T) {
	for _, change := range []string{"remove", "build"} {
		t.Run(change, func(t *testing.T) {
			f, m, app := sharedFixture(t)
			ctx := t.Context()
			entry := EntryDefinition{ID: *app.EntryID, PublicHost: app.PublicHost, Shared: &SharedProfile{
				ScriptSHA256: issuesScriptHash, Adapter: sharedProfile, Build: strings.Repeat("a", 64),
				Routes: []SharedRoute{{Tenant: app.TenantID, SiteID: app.SiteID, TargetURL: app.TargetURL}},
			}}
			catalog := EntryCatalog{ConsoleURL: f.s.options.ConsoleURL, Entries: []EntryDefinition{entry}}
			other := EntryDefinition{ID: uuid.NewString(), PublicHost: entry.PublicHost}
			if _, err := PlanEntries(ctx, f.db, EntryCatalog{ConsoleURL: catalog.ConsoleURL, Entries: []EntryDefinition{other}}); err == nil {
				t.Fatal("reused a shared hostname for an independent site")
			}
			original := f.s.options.SharedEntryDigests[app.PublicHost]
			ref := fixtureReference()
			issue := func() Launch {
				t.Helper()
				l, err := f.s.Launch(f.alice, app.TenantID, app.ID, app.Version, ref)
				if err != nil {
					t.Fatal(err)
				}
				return l
			}
			w := httptest.NewRecorder()
			m.entry(ctx, w, httptest.NewRequest("GET", issue().EntryURL, nil))
			if w.Code != http.StatusSeeOther {
				t.Fatal(w.Code)
			}
			r := httptest.NewRequest("GET", w.Header().Get("Location"), nil)
			r.Host = app.PublicHost
			for _, c := range w.Result().Cookies() {
				r.AddCookie(c)
			}
			p, token, err := m.pages.resolve(r, w.Result().Cookies()[0].Value)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = m.authenticatePage(ctx, p, token, app.PublicHost, original); err != nil {
				t.Fatal(err)
			}
			pending := launchToken(t, issue())
			apply := func(c EntryCatalog) {
				t.Helper()
				plan, err := PlanEntries(ctx, f.db, c)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = ApplyEntries(ctx, f.db, c, plan.SHA256, true); err != nil {
					t.Fatal(err)
				}
			}
			if change == "remove" {
				apply(EntryCatalog{ConsoleURL: catalog.ConsoleURL})
			} else {
				next := *entry.Shared
				next.Build = strings.Repeat("b", 64)
				entry.Shared = &next
				apply(EntryCatalog{ConsoleURL: catalog.ConsoleURL, Entries: []EntryDefinition{entry}})
			}
			if f.s.checkSharedEntries(ctx, nil) == nil {
				t.Fatal("unreviewed catalog accepted")
			}
			apply(catalog)
			if err = f.s.checkSharedEntries(ctx, nil); err != nil {
				t.Fatal(err)
			}
			if _, err = f.s.EntryReference(ctx, pending, app.PublicHost); err == nil {
				t.Fatal("old ticket restored")
			}
			if _, err = m.authenticatePage(ctx, p, token, app.PublicHost, original); err == nil {
				t.Fatal("old page restored")
			}
			if _, _, err = m.pages.resolve(r, w.Result().Cookies()[0].Value); err == nil {
				t.Fatal("page retained after rejection")
			}
			var fresh Application
			if err = f.db.Where("id = ?", app.ID).Take(&fresh).Error; err != nil {
				t.Fatal(err)
			}
			if fresh.RoutingRevision != app.RoutingRevision+2 || fresh.Version != app.Version+2 {
				t.Fatal("missing revisions")
			}
			_, err = f.s.Launch(f.alice, app.TenantID, app.ID, fresh.Version, ref)
			requireError(t, err, ErrAdmissionChanged)
		})
	}
}

// Exercise the HTTP admission path with an owned socket. The browser test
// supplies the positive WSS dial and checks its own negative request group.
func TestSharedRejectedBeforeBusinessDial(t *testing.T) {
	for _, name := range []string{"foreign-user", "other-entry", "old-routing", "expired-session", "different-source-reference"} {
		t.Run(name, func(t *testing.T) {
			f, m, app := sharedFixture(t)
			m.root = t.Context()
			m.streams = make(chan struct{}, 16)
			m.pending = make(chan struct{}, pendingRequestLimit)
			ref := fixtureReference()
			launch, err := f.s.Launch(f.alice, app.TenantID, app.ID, app.Version, ref)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			m.entry(t.Context(), w, httptest.NewRequest("GET", launch.EntryURL, nil))
			if w.Code != http.StatusSeeOther {
				t.Fatal(w.Code)
			}
			host := app.PublicHost
			switch name {
			case "foreign-user":
				other, _ := identity.FromContext(f.bob)
				m.options.Verify = func(context.Context, SessionReference) (identity.Principal, error) { return other, nil }
			case "other-entry":
				host = "other.example"
				m.options.SharedEntryDigests = map[string]string{host: strings.Repeat("b", 64)}
			case "old-routing":
				err = f.db.Model(&Application{}).Where("id = ?", app.ID).Update("routing_revision", app.RoutingRevision+1).Error
			case "expired-session":
				err = f.db.Model(&gatewaySession{}).Where("application_id = ?", app.ID).Update("expires_at", time.Now().Add(-time.Second)).Error
			case "different-source-reference":
				err = f.db.Model(&gatewaySession{}).Where("application_id = ?", app.ID).Update("session_reference", strings.Repeat("b", 64)).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewUnstartedServer(http.HandlerFunc(m.gateway))
			srv.Config.ConnContext = ConnectionContext
			srv.StartTLS()
			defer srv.Close()
			r, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL+w.Header().Get("Location"), nil)
			if err != nil {
				t.Fatal("create request")
			}
			r.Host = host
			for _, c := range w.Result().Cookies() {
				r.AddCookie(c)
			}
			before := m.SharedDialCount()
			res, err := srv.Client().Do(r)
			if err != nil {
				t.Fatal("request failed")
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusUnauthorized || m.SharedDialCount() != before {
				t.Fatalf("rejection status %d, business dials %d", res.StatusCode, m.SharedDialCount()-before)
			}
		})
	}
}
