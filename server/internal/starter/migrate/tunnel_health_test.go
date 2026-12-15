package migrate

import (
	"context"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
)

func TestHealthMigrationHasOneOfflineCapacityRowAndNoInventedHistory(t *testing.T) {
	db := testutil.Open(t)
	if err := Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("starter_tunnel_health_capacity").Where("id=1").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("offline capacity singleton missing", err)
	}
	for _, table := range []string{"starter_tunnel_health_profiles", "starter_tunnel_health_delegations", "starter_tunnel_health_samples"} {
		if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("migration inferred health or a monitoring grant", table, err)
		}
	}
	if err := db.Exec("INSERT INTO starter_tunnel_health_capacity(id) VALUES(2)").Error; err == nil {
		t.Fatal("capacity accepts a second lock domain")
	}
	if err := Install(context.Background(), db); err != nil {
		t.Fatal("offline replay must retain one row", err)
	}
	if err := db.Table("starter_tunnel_health_capacity").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("offline replay duplicated capacity", err)
	}
}
