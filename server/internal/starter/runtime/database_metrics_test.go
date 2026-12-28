package runtime

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// Text exposition is authorized even when every database connection is in use.
// A rejected governance change must still count the lock it actually took.
func TestDatabasePressureMetrics(t *testing.T) {
	f := newAdminFixture(t, false)
	const token = "only-metrics-observers-get-access"
	read := func(engine *gin.Engine, credential string, want int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/metrics", nil)
		r.Header.Set("X-Starter-Observe-Token", credential)
		r.Header.Set("x-token", f.token)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("metrics returned %d", w.Code)
		}
		return w.Body.String()
	}
	read(Routers(), token, 404)
	suiteConfig.Starter.Operations = true
	suiteConfig.Starter.ObserveTokenEnv = "STARTER_TEST_METRICS"
	t.Setenv(suiteConfig.Starter.ObserveTokenEnv, token)
	engine := Routers()
	read(engine, "", 401)
	adminCall(t, engine, "POST", "/starter/tenants/private-space/roles", f.token, 400)
	pool, e := f.db.DB()
	mustAdmin(t, e)
	conn, e := pool.Conn(t.Context())
	mustAdmin(t, e)
	defer conn.Close()
	exposition := read(engine, token, 200)
	for _, expected := range []string{
		"starter_governance_lock_attempts_total 1\n", "starter_governance_lock_acquired_total 1\n",
		"starter_governance_lock_waiting 0\n", "starter_governance_lock_held 0\n",
		"starter_governance_lock_wait_seconds_total ", "starter_governance_lock_held_seconds_total ",
		"starter_db_pool_max_open_connections 1\n", "starter_db_pool_in_use_connections 1\n",
		"starter_db_pool_idle_connections 0\n", "starter_db_pool_open_connections 1\n",
		"starter_db_pool_waits_total ", "starter_db_pool_wait_seconds_total ",
	} {
		if !strings.Contains(exposition, "\n"+expected) {
			t.Errorf("missing %q", expected)
		}
	}
	for _, private := range []string{f.token, f.subject, token, "private-space", "starter_identity_settings", "SELECT ", "UPDATE ", "starter_governance_lock_attempts_total{"} {
		if strings.Contains(exposition, private) {
			t.Fatal("unexpected private or high-cardinality metric")
		}
	}
	mustAdmin(t, conn.Close())
	if s := read(Routers(), token, 200); !strings.Contains(s, "starter_governance_lock_attempts_total 0\n") {
		t.Fatal("metrics crossed runtime instances")
	}
}
