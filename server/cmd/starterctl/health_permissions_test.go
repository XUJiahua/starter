package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	starterdb "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/dbopen"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOfflineHealthOwnerCLIRequiresExplicitPlanAndStoppedVersionedApply(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "operator.sqlite")
	t.Setenv("STARTER_DATABASE_DSN", path)
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	out, err := os.OpenFile(filepath.Join(dir, "stdout"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	os.Stdout = out
	invoke := func(command string, args ...string) error {
		os.Args = append([]string{"starterctl", command, "-driver", "sqlite"}, args...)
		return run()
	}
	if err = invoke("install"); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(starterdb.SQLite(path), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	actor := identity.GVA(uuid.NewString())
	if err = testfixture.Account(context.Background(), db, actor.Subject); err != nil {
		t.Fatal(err)
	}
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, tunnel.Spec)
	if _, err = testfixture.Bootstrap(context.Background(), db, catalog, "alpha", []testfixture.MemberInput{{Subject: actor.Subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{actor.Subject}); err != nil {
		t.Fatal(err)
	}
	var owner identitystore.Role
	if err = db.Where("tenant_id='alpha' AND builtin_key='tenant_owner'").Take(&owner).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Where("role_id=? AND permission_key LIKE ?", owner.ID, "tunnel.applications.health.%").Delete(&identitystore.Permission{}).Error; err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"-tenant", "alpha", "-plan-sha256", "0000000000000000000000000000000000000000000000000000000000000000"}} {
		if err = invoke("tunnel-health-owner-permission-apply", args...); err == nil {
			t.Fatal("health apply omitted explicit stopped plan")
		}
	}
	if err = out.Truncate(0); err != nil {
		t.Fatal(err)
	}
	out.Seek(0, 0)
	if err = invoke("tunnel-health-owner-permission-plan", "-tenant", "alpha"); err != nil {
		t.Fatal(err)
	}
	out.Seek(0, 0)
	var plan tunnel.OwnerPermissionPlan
	decoder := json.NewDecoder(out)
	if err = decoder.Decode(&plan); err != nil || len(plan.Missing) != 4 || plan.Format != "starter-tunnel-health-owner-permissions/v1" {
		t.Fatal("explicit CLI plan missing", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		t.Fatal("plan output not one JSON document")
	}
	if err = invoke("tunnel-health-owner-permission-apply", "-tenant", "alpha", "-ack-stopped", "-plan-sha256", plan.SHA256); err != nil {
		t.Fatal(err)
	}
	if err = invoke("tunnel-health-owner-permission-apply", "-tenant", "alpha", "-ack-stopped", "-plan-sha256", plan.SHA256); err == nil {
		t.Fatal("old health CLI plan replayed")
	}
	var current identitystore.Role
	if err = db.Where("id=?", owner.ID).Take(&current).Error; err != nil || current.Version != owner.Version+1 {
		t.Fatal("CLI health grant lacks role version", err)
	}
}
