package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/google/uuid"
)

// Explicit performance job, outside the fixed security denominators. Ordinary
// correctness runs do not claim a benchmark when no report destination was given.
func TestProductQueryPerformance(t *testing.T) {
	destination := os.Getenv("STARTER_PERFORMANCE_REPORT")
	if destination == "" {
		t.Skip("explicit private STARTER_PERFORMANCE_REPORT required")
	}
	f, _ := customerSetup(t)
	service := customers.New(f.db)
	type sample struct {
		Rows          int     `json:"rows"`
		Scope         string  `json:"scope"`
		FirstMS       float64 `json:"firstMs"`
		MedianMS      float64 `json:"medianMs"`
		P95MS         float64 `json:"p95Ms"`
		BaselineP95MS float64 `json:"baselineP95Ms"`
		Ratio         float64 `json:"ratio"`
		BudgetPassed  bool    `json:"budgetPassed"`
	}
	samples := []sample{}
	plans := []map[string]any{}
	now := time.Now().UTC()
	for _, count := range []int{60, 10000} {
		mustAdmin(t, f.db.Where("name LIKE ?", "Performance %").Delete(&customers.Record{}).Error)
		records := make([]customers.Record, count)
		for i := range records {
			owner := f.subjects[0]
			if i%3 == 0 {
				owner = f.subjects[1]
			}
			records[i] = customers.Record{ID: uuid.NewString(), TenantID: "alpha", OwnerID: owner, Name: fmt.Sprintf("Performance %05d", i), Phone: "", Version: 1, CreatedAt: now, UpdatedAt: now}
		}
		// Disposable fixture loading only; not a production import or a UI bulk-write feature.
		mustAdmin(t, f.db.CreateInBatches(&records, 100).Error)
		for _, user := range []int{0, 2} {
			ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: f.subjects[user]})
			scope := "own"
			if user == 2 {
				scope = "tenant"
			}
			sql := "EXPLAIN QUERY PLAN SELECT id,name FROM starter_customers WHERE tenant_id=? AND deleted_at IS NULL"
			args := []any{"alpha"}
			if f.db.Dialector.Name() == "postgres" {
				sql = "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) SELECT id,name FROM starter_customers WHERE tenant_id=? AND deleted_at IS NULL"
			}
			if user == 0 {
				sql += " AND owner_id=?"
				args = append(args, f.subjects[0])
			}
			function := "instr"
			if f.db.Dialector.Name() == "postgres" {
				function = "strpos"
			}
			sql += " AND " + function + "(name,?)>0 ORDER BY name DESC,id DESC LIMIT 21"
			args = append(args, "Performance")
			var plan []map[string]any
			mustAdmin(t, f.db.Raw(sql, args...).Scan(&plan).Error)
			plans = append(plans, map[string]any{"rows": count, "scope": scope, "plan": plan})
			measure := func(query customers.Query) (first float64, values []float64) {
				for i := 0; i < 21; i++ {
					started := time.Now()
					rows, meta, err := service.Query(ctx, "alpha", query)
					elapsed := float64(time.Since(started).Nanoseconds()) / 1e6
					mustAdmin(t, err)
					if len(rows) != 20 || !meta.HasMore {
						t.Fatal("performance fixture page is not real", len(rows), meta)
					}
					for _, row := range rows {
						if row.TenantID != "alpha" || (user == 0 && row.OwnerID != f.subjects[0]) {
							t.Fatal("performance query escaped scope")
						}
					}
					if i == 0 {
						first = elapsed
					} else {
						values = append(values, elapsed)
					}
				}
				sort.Float64s(values)
				return
			}
			_, baseline := measure(customers.Query{Limit: 20, Sort: "id"})
			first, values := measure(customers.Query{Limit: 20, Q: "Performance", Sort: "name", Direction: "desc"})
			p95 := values[int(math.Ceil(.95*float64(len(values))))-1]
			base := baseline[int(math.Ceil(.95*float64(len(baseline))))-1]
			samples = append(samples, sample{Rows: count, Scope: scope, FirstMS: first, MedianMS: (values[9] + values[10]) / 2, P95MS: p95, BaselineP95MS: base, Ratio: p95 / base, BudgetPassed: p95 < 500 && p95 <= 2*base})
		}
	}
	report := map[string]any{"format": "starter-query-performance/v1", "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "cpus": runtime.NumCPU(), "database": f.db.Dialector.Name(), "measurement": "first +20 repeated real service queries, full authorization, no browser timing claims", "baseline": "same service authorization and unfiltered id-sorted20; candidate literal name query +name/id sort", "fixture": "60/10000 explicitly loaded disposable business rows, one third foreign owner", "samples": samples, "plans": plans}
	raw, err := json.MarshalIndent(report, "", "  ")
	mustAdmin(t, err)
	// Refuse overwrite and keep the report private; callers bind commit/source externally.
	if !filepath.IsAbs(destination) {
		t.Fatal("private report requires absolute path")
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	mustAdmin(t, err)
	_, err = file.Write(raw)
	mustAdmin(t, err)
	mustAdmin(t, file.Close())
	for _, s := range samples {
		if !s.BudgetPassed {
			t.Errorf("query budget exceeded (%d %s); see private measurement and investigate", s.Rows, s.Scope)
		}
	}
}
