package tunnel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"github.com/google/uuid"
)

const fixtureDomain = "apps.example.net"

// This is a disposable persisted ingress fixture. The live TLS challenge
// (including rejection of other instances) has its own loopback TLS tests.
func activateFixtureDomain(t *testing.T, f *serviceFixture, console string) {
	t.Helper()
	if err := f.db.Exec("INSERT INTO starter_platform_modules(module,enabled,version,updated_at,domain_suffix,domain_check,checked_at,checked_origin) VALUES('tunnel',TRUE,2,? ,?,'passed',?,?)", time.Now().UTC(), fixtureDomain, time.Now().UTC(), console).Error; err != nil {
		t.Fatal(err)
	}
	f.s.options.AllowedHosts = nil
	f.s.options.Suffix = fixtureDomain
}

func TestManagedDomainAllocationScopeAndCooldown(t *testing.T) {
	f := setupService(t)
	activateFixtureDomain(t, f, f.s.options.ConsoleURL)
	site := createSite(t, f, f.alice, "alpha")
	other := createSite(t, f, f.bob, "beta")
	input := appInput(site, "")
	for _, test := range []struct{ slug, code string }{
		{"www", "slug_reserved"}, {"api", "slug_reserved"}, {"admin", "slug_reserved"}, {"console", "slug_reserved"},
		{"-test", "slug_invalid"}, {"test-", "slug_invalid"}, {"xn--hi", "slug_invalid"}, {"a.b", "slug_invalid"}, {"A", "slug_invalid"}, {strings.Repeat("a", 47), "slug_invalid"},
	} {
		input.Slug = test.slug
		if _, e := f.s.CreateApplication(f.alice, "alpha", site.ID, input); access.ReasonCode(e) != test.code {
			t.Errorf("slug %q: %v", test.slug, e)
		}
	}
	input.Slug = "inventory"
	input.PublicHost = "chosen-aaaaaaaaaaaaaaaa." + fixtureDomain
	_, e := f.s.CreateApplication(f.alice, "alpha", site.ID, input)
	requireError(t, e, ErrInvalid)
	input.PublicHost = ""
	for _, actor := range []context.Context{f.bob, context.Background()} {
		if _, e = f.s.CreateApplication(actor, "alpha", site.ID, input); e == nil {
			t.Fatal("foreign or anonymous parent")
		}
	}
	if _, e = f.s.CreateApplication(f.alice, "beta", site.ID, input); e == nil {
		t.Fatal("tenant selector changed parent")
	}
	app, e := f.s.CreateApplication(f.alice, "alpha", site.ID, input)
	if e != nil {
		t.Fatal(e)
	}
	if app.Slug != input.Slug || tunneldomain.Slug(app.PublicHost, fixtureDomain) != app.Slug || app.EntryID != nil || app.Shared {
		t.Fatal("invalid allocated origin")
	}
	otherInput := appInput(other, "")
	otherInput.Slug = app.Slug
	createOther := func() (Application, error) { return f.s.CreateApplication(f.bob, "beta", other.ID, otherInput) }
	if _, e = createOther(); access.ReasonCode(e) != "slug_taken" {
		t.Fatal("cross-tenant collision", e)
	}
	edit := input
	edit.Title = "new display name"
	edit.PublicHost = "inventory-bbbbbbbbbbbbbbbb." + fixtureDomain
	_, e = f.s.UpdateApplication(f.alice, "alpha", app.ID, edit, app.Version)
	requireError(t, e, ErrInvalid)
	edit.PublicHost = ""
	next, e := f.s.UpdateApplication(f.alice, "alpha", app.ID, edit, app.Version)
	if e != nil || next.PublicHost != app.PublicHost || next.Slug != input.Slug {
		t.Fatal("update changed address", e)
	}
	requireError(t, f.s.DeleteApplication(f.alice, "alpha", app.ID, app.Version), ErrConflict)
	if e = f.s.DeleteApplication(f.alice, "alpha", app.ID, next.Version); e != nil {
		t.Fatal(e)
	}
	if _, e = createOther(); access.ReasonCode(e) != "slug_cooling" {
		t.Fatal("missing cooldown", e)
	}
	age := func(d time.Duration) {
		if e := f.db.Model(&Application{}).Where("id=?", app.ID).UpdateColumn("updated_at", time.Now().UTC().Add(-d)).Error; e != nil {
			t.Fatal(e)
		}
	}
	age(7*24*time.Hour - time.Hour)
	if _, e = createOther(); access.ReasonCode(e) != "slug_cooling" {
		t.Fatal("cooldown too short", e)
	}
	age(7*24*time.Hour + time.Hour)
	claimed, e := createOther()
	if e != nil || claimed.Slug != app.Slug || claimed.PublicHost == app.PublicHost {
		t.Fatal("old browser origin reused", e)
	}
	if _, e = identityadmin.OperatorSetModule(t.Context(), f.db, "tunnel", false, "stop"); e != nil {
		t.Fatal(e)
	}
	if _, e = identityadmin.OperatorTunnelDomain(t.Context(), f.db, "changed.example.org", f.s.options.ConsoleURL); access.ReasonCode(e) != "domain_in_use" {
		t.Fatal("live address invalidated", e)
	}
	input.Slug = "after-stop"
	if _, e = f.s.CreateApplication(f.alice, "alpha", site.ID, input); !errors.Is(e, ErrConflict) {
		t.Fatal("stale service allocated after stop", e)
	}
}

func TestManagedSetupIdempotenceAndAudit(t *testing.T) {
	f := setupService(t)
	activateFixtureDomain(t, f, f.s.options.ConsoleURL)
	f.s.options.ManagementOnly = true
	input := SetupInput{RequestID: uuid.NewString(), Title: "库存管理", TargetURL: "http://private.example:8080"}
	bad := input
	bad.EntryID = uuid.NewString()
	_, err := f.s.CreateSetup(f.alice, "alpha", bad)
	requireError(t, err, ErrInvalid)
	view, err := f.s.CreateSetup(f.alice, "alpha", input)
	if err != nil || view.NextStep != "management_only" || view.Application.Slug != "ku-cun-guan-li" || view.Application.EntryID != nil {
		t.Fatal("generated slug", view.Application.Slug, err)
	}
	again, err := f.s.CreateSetup(f.alice, "alpha", input)
	if err != nil || again.NextStep != "management_only" || !again.Replayed || again.Application.PublicHost != view.Application.PublicHost {
		t.Fatal("replay regenerated a host", err)
	}
	bad = input
	bad.Slug = "alternate"
	_, err = f.s.CreateSetup(f.alice, "alpha", bad)
	requireError(t, err, ErrConflict)
	edit := SetupEdit{Version: 1, ApplicationVersion: 1, Title: "renamed", TargetURL: "http://second.example:8080"}
	next, err := f.s.UpdateSetup(f.alice, "alpha", view.Setup.ID, edit)
	if err != nil || next.Application.PublicHost != view.Application.PublicHost {
		t.Fatal("setup origin changed", err)
	}
	bad.RequestID = uuid.NewString()
	if err = f.db.Migrator().DropTable(&audit.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.CreateSetup(f.alice, "alpha", bad); err == nil {
		t.Fatal("accepted application without audit")
	}
	var count int64
	if err = f.db.Model(&Application{}).Where("slug=?", bad.Slug).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("failed transaction reserved slug")
	}
}

func TestReapproveOnlyPreviouslyPublishedHosts(t *testing.T) {
	f := setupService(t)
	c := registerEntries(t, f)
	if err := f.db.Model(&Entry{}).Where("enabled=TRUE").Updates(map[string]any{"enabled": false, "version": 2}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := identityadmin.OperatorSetModule(t.Context(), f.db, "tunnel", true, "blocked before review"); access.ReasonCode(err) != "domain_required" {
		t.Fatal("unreviewed migration reactivated", err)
	}
	c.Entries = c.Entries[:1]
	plan, err := PlanEntries(t.Context(), f.db, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyEntries(t.Context(), f.db, c, plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	if _, err = identityadmin.OperatorSetModule(t.Context(), f.db, "tunnel", true, "reviewed subset"); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.ListEntries(f.alice, "alpha")
	if err != nil || len(got) != 1 || got[0].ID != c.Entries[0].ID || got[0].Version != 3 {
		t.Fatal("published outside reviewed intersection", got, err)
	}
}
