package runtime

import (
	"context"
	"github.com/flipped-aurora/gin-vue-admin/server/config"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Suite-local test state replaces legacy process globals. Tests do not run in parallel.
var suiteConfig config.Server
var suiteDB *gorm.DB

type adminFixture struct {
	db             *gorm.DB
	subject, token string
	config         config.Server
}

func mustAdmin(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func newAdminFixture(t *testing.T, enabled bool) *adminFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	oldCfg, oldDB := suiteConfig, suiteDB
	t.Cleanup(func() { suiteConfig, suiteDB = oldCfg, oldDB })
	db := testutil.Open(t)
	suiteDB = db
	suiteConfig = config.Server{Starter: config.Starter{Environment: "production"}, System: config.System{DbType: "sqlite", DisableAutoMigrate: true}}
	mustAdmin(t, migrate.Install(context.Background(), db))

	uid := uuid.New()
	mustAdmin(t, insertFixtureUser(db, 1, uid.String(), 1))
	token, err := issueToken(db, 1, uid)
	mustAdmin(t, err)
	return &adminFixture{db: db, subject: "gva:" + uid.String(), token: token, config: suiteConfig}
}
func Routers() *gin.Engine {
	engine, err := New(suiteDB, suiteConfig, zap.NewNop())
	if err != nil {
		panic(err)
	}
	return engine
}
func issueToken(db *gorm.DB, id uint, uid uuid.UUID) (string, error) {
	return testfixture.Token(context.Background(), db, "gva:"+uid.String())
}
func adminCall(t *testing.T, engine http.Handler, method, path, token string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("x-token", token)
	}
	req.Header.Set("x-role", "admin")
	req.Header.Set("x-platform-admin", "true")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s %s want %d got %d: %s", method, path, status, w.Code, w.Body.String())
	}
	return w
}
func platformFixtureGrant(ctx context.Context, db *gorm.DB, subject string, enabled bool) error {
	seed, e := testfixture.Bootstrap(ctx, db, modules.Catalog(), "", nil, nil)
	if e != nil {
		return e
	}
	return testfixture.BindRole(ctx, db, modules.Catalog(), "", subject, seed.AdminRole, enabled)
}
func insertFixtureUser(db *gorm.DB, id uint, uid string, enable int) error {
	if err := testfixture.Account(context.Background(), db, "gva:"+uid); err != nil {
		return err
	}
	return db.Table("starter_accounts").Where("id=?", uid).Updates(map[string]any{"enabled": enable == 1, "display_name": "Fixture"}).Error
}
func passwordHash(raw string) string {
	v, _ := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.DefaultCost)
	return string(v)
}
