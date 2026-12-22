package runtime

import (
	"context"
	"github.com/flipped-aurora/gin-vue-admin/server/config"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"go.uber.org/zap"
	"testing"
)

func TestOnlyStarterRoutesRegistered(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if err := migrate.Install(ctx, db); err != nil {
		t.Fatal(err)
	}
	cfg := config.Server{Starter: config.Starter{Projects: true, HeaderOnly: true}}
	engine, err := New(db, cfg, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"/health": true, "/base/login": true, "/base/captcha": true}
	for _, r := range engine.Routes() {
		if !allowed[r.Path] && (len(r.Path) < 9 || r.Path[:9] != "/starter/") {
			t.Fatalf("retired route registered: %s %s", r.Method, r.Path)
		}
	}
	for _, forbidden := range []string{"/init/initdb", "/init/checkdb", "/menu/getMenu", "/user/getUserInfo", "/authority/getAuthorityList", "/casbin/getPolicyPathByAuthorityId", "/autoCode/createTemp", "/sysError/createSysError", "/fileUploadAndDownload/upload", "/swagger/*any"} {
		for _, r := range engine.Routes() {
			if r.Path == forbidden {
				t.Fatal("retired route", forbidden)
			}
		}
	}
}
