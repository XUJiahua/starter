package auditread

import (
	"context"
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/requestmeta"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestExplicitScopeCursorAndRequestContext(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if e := migrate.Install(ctx, db); e != nil {
		t.Fatal(e)
	}
	ids := requestmeta.IDs{RequestID: uuid.NewString(), TraceID: "12345678901234567890123456789012", SpanID: "1234567890123456"}
	for i, tenant := range []string{"alpha", "beta", "alpha"} {
		a := starteraudit.Event{ID: uuid.NewString(), TenantID: tenant, Actor: "operator", Action: "test", CreatedAt: time.Unix(int64(i), 0)}
		if e := db.WithContext(requestmeta.With(ctx, ids)).Create(&a).Error; e != nil {
			t.Fatal(e)
		}
	}
	for _, args := range []struct {
		tenant string
		global bool
		limit  int
	}{{"", false, 1}, {"alpha", true, 1}, {"", true, 101}, {"bad tenant", false, 1}} {
		if _, e := Read(ctx, db, args.tenant, args.global, "", args.limit); e == nil {
			t.Fatal("unsafe audit selection")
		}
	}
	rows, e := Read(ctx, db, "alpha", false, "", 1)
	if e != nil || len(rows) != 1 || rows[0].RequestID != ids.RequestID || rows[0].TraceID != ids.TraceID {
		t.Fatal(rows, e)
	}
	next, e := Read(ctx, db, "alpha", false, rows[0].ID, 100)
	if e != nil || len(next) != 1 {
		t.Fatal(next, e)
	}
	beta, _ := Read(ctx, db, "beta", false, "", 1)
	if _, e := Read(ctx, db, "alpha", false, beta[0].ID, 100); e == nil {
		t.Fatal("cross-tenant cursor")
	}
	all, e := Read(ctx, db, "", true, "", 100)
	if e != nil || len(all) != 3 {
		t.Fatal(all, e)
	}
}
