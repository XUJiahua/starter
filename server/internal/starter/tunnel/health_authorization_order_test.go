package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
)

func TestManualHealthCatalogMismatchPreservesHTTPAuthorityAndResourceScope(t *testing.T) {
	f, app, p := configuredHealth(t)
	m, err := NewModule(context.Background(), f.db, ModuleOptions{Build: testConnectionHello().Info, ConsoleURL: f.s.options.ConsoleURL, ApplicationHosts: f.s.options.AllowedHosts, Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil }, Verify: func(context.Context, SessionReference) (identity.Principal, error) {
		return identity.FromContext(f.alice)
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if m.Close(ctx) != nil {
			t.Error("owned Module did not join")
		}
	})
	f.s = m.service
	engine := gin.New()
	routecontract.Register(engine.Group("/api/starter"), m.ManagementRoutes())
	body := fmt.Sprintf(`{"profileVersion":%d,"routingRevision":%d}`, p.Version, app.RoutingRevision)
	request := func(ctx context.Context, tenant string) *httptest.ResponseRecorder {
		path := "/api/starter/tenants/" + tenant + "/tunnel/applications/" + app.ID + "/health-check"
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	// An actual Module/adapter with no connected Agent: the matched authorized
	// baseline is deferred, not an invented successful health/network sample.
	if w := request(f.alice, "alpha"); w.Code != http.StatusOK {
		t.Fatalf("matched authorized baseline=%d", w.Code)
	}
	original := *m.service.catalog
	// Only test-owned memory is altered to simulate a stale private revision.
	// No opaque Bundle, operator catalogue or external resource is constructed.
	stale := original
	stale.revision++
	m.service.catalog = &stale
	t.Run("authorized mismatch remains409", func(t *testing.T) {
		if w := request(f.alice, "alpha"); w.Code != 409 {
			t.Fatalf("authorized mismatch status=%d", w.Code)
		}
	})
	t.Run("foreign owner remains404", func(t *testing.T) {
		if w := request(f.bob, "alpha"); w.Code != 404 {
			t.Fatalf("foreign owner status=%d", w.Code)
		}
	})
	t.Run("foreign tenant remains404", func(t *testing.T) {
		if w := request(f.alice, "beta"); w.Code != 404 {
			t.Fatalf("foreign tenant status=%d", w.Code)
		}
	})
	f.removePermission(t, "tunnel.applications.health.check")
	t.Run("revoked check remains403", func(t *testing.T) {
		if w := request(f.alice, "alpha"); w.Code != 403 {
			t.Fatalf("no check permission status=%d", w.Code)
		}
	})
	m.service.catalog = &original
	t.Run("revoked check matched catalog remains403", func(t *testing.T) {
		if w := request(f.alice, "alpha"); w.Code != 403 {
			t.Fatalf("matched revoked status=%d", w.Code)
		}
	})
	var count int64
	if err = f.db.Model(&HealthSample{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("denied/deferred request wrote a sample", err)
	}
	if len(m.verification) != 0 || len(m.streams) != 0 {
		t.Fatal("denied/deferred request retained network capacity")
	}
}

func TestManualHealthFinalPermissionPrecedesCatalogFence(t *testing.T) {
	f, app, p := configuredHealth(t)
	pinned := syntheticHealthProof(t, f, app) // existing DB-fence-only fixture, no network claim
	start, err := f.s.captureManualHealth(f.alice, "alpha", app.ID, HealthCheckInput{p.Version, app.RoutingRevision})
	if err != nil {
		t.Fatal(err)
	}
	stored, failed, err := f.s.commitManualHealth(f.alice, start, pinned, healthRow(app, p, time.Now().UTC()), func() bool { return true })
	if err != nil || !stored || failed {
		t.Fatal("matched authorized commit failed", err)
	}
	f.s.catalog = &runtimeAgentCatalog{current: testConnectionHello().Info, revision: 1, manifest: "[]"}
	t.Run("authorized mismatch remains admission changed", func(t *testing.T) {
		stored, failed, err = f.s.commitManualHealth(f.alice, start, pinned, healthRow(app, p, time.Now().UTC()), func() bool { return true })
		if !errors.Is(err, ErrAdmissionChanged) || stored || failed {
			t.Fatal("authorized mismatch lost catalogue fence", err)
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		send(c, nil, err)
		if w.Code != 409 {
			t.Fatalf("actual error mapper=%d", w.Code)
		}
	})
	f.removePermission(t, "tunnel.applications.health.check")
	t.Run("final revocation remains forbidden", func(t *testing.T) {
		stored, failed, err = f.s.commitManualHealth(f.alice, start, pinned, healthRow(app, p, time.Now().UTC()), func() bool { return true })
		if !errors.Is(err, ErrForbidden) || stored || failed {
			t.Fatal("final permission did not precede catalogue", err)
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		send(c, nil, err)
		if w.Code != 403 {
			t.Fatalf("actual forbidden error mapper=%d", w.Code)
		}
	})
	var count int64
	if e := f.db.Model(&HealthSample{}).Count(&count).Error; e != nil || count != 1 {
		t.Fatal("rejected commit changed sample count", e)
	}
}
