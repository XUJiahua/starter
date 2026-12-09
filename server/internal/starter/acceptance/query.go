package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/listquery"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modulecontract"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"gorm.io/gorm"
)

// QueryChecks are additional to the unchanged fixed28 and independent role14.
var QueryChecks = []string{"01_anonymous_query", "02_own_has_more_ceiling", "03_cross_page_authorized_data", "04_sort_and_id_tie", "05_strict_query_parameters", "06_literal_search_or_disabled", "07_declared_filter_or_rejection", "08_tenant_reader_metadata", "09_query_after_revocation", "10_query_authorization_failure", "11_service_direct_query", "12_query_versions_and_audit_rollback"}

func (f *fixture) query(user int, raw string, status int) ([]map[string]any, listquery.Meta) {
	f.t.Helper()
	req := httptest.NewRequest("GET", f.path("alpha", "")+raw, nil)
	if user >= 0 {
		req.Header.Set("x-token", f.tokens[user])
	}
	req.Header.Set("x-owner-id", "forged")
	req.Header.Set("x-tenant-id", "beta")
	req.Header.Set("x-role", "admin")
	response := httptest.NewRecorder()
	f.engine.ServeHTTP(response, req)
	if response.Code != status {
		f.t.Fatalf("query want%d got%d: %s", status, response.Code, response.Body.String())
	}
	if status != 200 {
		return nil, listquery.Meta{}
	}
	var body struct {
		Code int              `json:"code"`
		Data []map[string]any `json:"data"`
		Meta *listquery.Meta  `json:"meta"`
	}
	must(f.t, json.Unmarshal(response.Body.Bytes(), &body))
	if body.Code != 0 || body.Data == nil || body.Meta == nil {
		f.t.Fatal("query must return array plus explicit metadata")
	}
	var envelope map[string]json.RawMessage
	must(f.t, json.Unmarshal(response.Body.Bytes(), &envelope))
	for key := range envelope {
		if key != "code" && key != "data" && key != "msg" && key != "meta" {
			f.t.Fatal("unexpected query envelope metadata", key)
		}
	}
	var metadata map[string]json.RawMessage
	must(f.t, json.Unmarshal(envelope["meta"], &metadata))
	if len(metadata) != 5 || metadata["limit"] == nil || metadata["offset"] == nil || metadata["hasMore"] == nil || metadata["count"] == nil || metadata["countCapped"] == nil {
		f.t.Fatal("metadata must contain exactly limit, offset, hasMore, count and countCapped")
	}
	for _, row := range body.Data {
		if row["tenantId"] != "alpha" || (user == 0 && row["ownerId"] != f.subjects[0]) {
			f.t.Fatal("query escaped authorized scope")
		}
	}
	return body.Data, *body.Meta
}
func RunQuery(t *testing.T, spec modulecontract.Manifest, register Register, service func(*gorm.DB) any) {
	for index, name := range QueryChecks {
		t.Run(name, func(t *testing.T) {
			f := setup(t, spec, register)
			switch index + 1 {
			case 1:
				f.query(-1, "?sort=id&limit=1", 401)
			case 2:
				rows, meta := f.query(0, "?sort=id&limit=1", 200)
				// The count is authorized before counting: foreign owners and tenants are excluded.
				if len(rows) != 1 || meta.HasMore || meta.Limit != 1 || meta.Offset != 0 || meta.Count != 1 || meta.CountCapped {
					t.Fatal("foreign owner/tenant affected own metadata", meta)
				}
			case 3:
				for i := 0; i < 65; i++ {
					f.create(0, "alpha")
				}
				rows, meta := f.query(0, "?sort=id&limit=20", 200)
				if len(rows) != 20 || !meta.HasMore || meta.Count != 66 || meta.CountCapped {
					t.Fatal("first page", len(rows), meta)
				}
				rows, meta = f.query(0, "?sort=id&limit=20&offset=60", 200)
				if len(rows) != 6 || meta.HasMore || meta.Offset != 60 || meta.Count != 66 {
					t.Fatal("last authorized page", len(rows), meta)
				}
			case 4:
				ids := []string{f.alice, f.create(0, "alpha"), f.create(0, "alpha"), f.create(0, "alpha")}
				sort.Strings(ids)
				// Explicit disposable operator fixture makes system-time sorts tie as well.
				must(t, f.db.Table("starter_"+spec.Name).Where("tenant_id=? AND owner_id=?", "alpha", f.subjects[0]).Updates(map[string]any{"created_at": time.Unix(1700000000, 0).UTC(), "updated_at": time.Unix(1700000000, 0).UTC()}).Error)
				field := "id"
				for _, candidate := range spec.Query.Sort {
					if candidate != "id" {
						field = candidate
						break
					}
				}
				for _, direction := range []string{"asc", "desc"} {
					expected := append([]string{}, ids...)
					if direction == "desc" {
						sort.Sort(sort.Reverse(sort.StringSlice(expected)))
					}
					rows, meta := f.query(0, "?limit=2&sort="+field+"&direction="+direction, 200)
					if len(rows) != 2 || rows[0]["id"] != expected[0] || rows[1]["id"] != expected[1] || !meta.HasMore {
						t.Fatal("unstable first tie page", rows, meta)
					}
					rows, meta = f.query(0, "?limit=2&offset=2&sort="+field+"&direction="+direction, 200)
					if len(rows) != 2 || rows[0]["id"] != expected[2] || rows[1]["id"] != expected[3] || meta.HasMore {
						t.Fatal("unstable last tie page", rows, meta)
					}
				}
			case 5:
				for _, raw := range []string{"?owner=forged", "?tenant=beta", "?q=a&q=b", "?sort=id%3BDROP", "?sort=", "?direction=ASC", "?direction=", "?limit=0", "?offset=100001", "?q=%FF", "?q=%0A", "?q=" + strings.Repeat("a", 101), "?filter.unknown=true"} {
					f.query(0, raw, 400)
				}
			case 6:
				if len(spec.Query.Search) == 0 {
					f.query(0, "?q=x", 400)
					break
				}
				field := spec.Query.Search[0]
				values := object(spec.Acceptance.Create)
				values[field] = "%"
				created := object(f.call(0, "POST", f.path("alpha", ""), encoded(values), 200))
				rows, _ := f.query(0, "?q=%25", 200)
				found := false
				for _, row := range rows {
					if !strings.Contains(row[field].(string), "%") {
						t.Fatal("wildcard search was not literal")
					}
					found = found || row["id"] == created["id"]
				}
				if !found {
					t.Fatal("literal special character record missing")
				}
			case 7:
				if len(spec.Query.Filters) == 0 {
					f.query(0, "?filter.unknown=true", 400)
					break
				}
				name := spec.Query.Filters[0]
				var field modulecontract.Field
				for _, f := range spec.Fields {
					if f.Name == name {
						field = f
					}
				}
				values := object(spec.Acceptance.Create)
				var wanted string
				if field.Type == "boolean" {
					values[name] = !values[name].(bool)
					wanted = fmt.Sprint(values[name])
				} else {
					values[name] = field.Enum[len(field.Enum)-1]
					wanted = values[name].(string)
				}
				created := object(f.call(0, "POST", f.path("alpha", ""), encoded(values), 200))
				rows, _ := f.query(0, "?filter."+name+"="+url.QueryEscape(wanted), 200)
				found := false
				for _, row := range rows {
					if !reflect.DeepEqual(row[name], values[name]) {
						t.Fatal("filter did not apply")
					}
					found = found || row["id"] == created["id"]
				}
				if !found {
					t.Fatal("filtered record missing")
				}
				f.query(0, "?filter."+name+"=not-a-value", 400)
			case 8:
				rows, meta := f.query(2, "?limit=1&sort=id", 200)
				if len(rows) != 1 || !meta.HasMore {
					t.Fatal("tenant reader metadata", meta)
				}
				rows, meta = f.query(2, "?limit=20&sort=id", 200)
				if len(rows) != 2 || meta.HasMore || meta.Count != 2 {
					t.Fatal("tenant reader ceiling", rows, meta)
				}
				f.query(3, "?sort=id&limit=1", 403)
			case 9:
				f.grant(0, "none", "none")
				f.query(0, "?sort=id&limit=1", 403)
			case 10:
				must(t, f.db.Callback().Row().Before("gorm:row").Register("query-auth-store-failure", func(tx *gorm.DB) {
					if strings.Contains(tx.Statement.SQL.String(), "starter_access_role_permissions") {
						tx.AddError(fmt.Errorf("authorization storage unavailable"))
					}
				}))
				t.Cleanup(func() { _ = f.db.Callback().Row().Remove("query-auth-store-failure") })
				f.query(0, "?sort=id&limit=1", 503)
			case 11:
				ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: f.subjects[0]})
				method := reflect.ValueOf(service(f.db)).MethodByName("Query")
				if !method.IsValid() {
					t.Fatal("missing service Query")
				}
				args := []reflect.Value{reflect.ValueOf(ctx), reflect.ValueOf("alpha"), reflect.ValueOf(listquery.Query{Limit: 1, Sort: "id"})}
				result := method.Call(args)
				if len(result) != 3 || !result[2].IsNil() {
					t.Fatal("service query failed")
				}
				var rows []map[string]any
				raw, err := json.Marshal(result[0].Interface())
				must(t, err)
				must(t, json.Unmarshal(raw, &rows))
				if meta := result[1].Interface().(listquery.Meta); len(rows) != 1 || rows[0]["ownerId"] != f.subjects[0] || meta.HasMore || meta.Count != 1 {
					t.Fatal("service direct query escaped own ceiling")
				}
				args[2] = reflect.ValueOf(listquery.Query{Limit: 1, Sort: "owner_id"})
				result = method.Call(args)
				if result[2].IsNil() {
					t.Fatal("direct service accepted unlisted sort")
				}
			case 12:
				f.query(0, "?sort=id", 200)
				f.call(0, "PATCH", f.path("alpha", f.alice), f.update(1), 200)
				f.call(0, "PATCH", f.path("alpha", f.alice), f.update(1), 409)
				before := f.auditCount()
				must(t, testfixture.FailAuditWrites(f.db))
				f.call(0, "PATCH", f.path("alpha", f.alice), f.update(2), 500)
				rows, _ := f.query(0, "?sort=id", 200)
				if len(rows) != 1 || rows[0]["version"] != float64(2) || f.auditCount() != before {
					t.Fatal("query observed failed audit mutation")
				}
				f.fields(encodedBytes(rows[0]), spec.Acceptance.Update)
			}
		})
	}
}
func encodedBytes(value any) []byte { data, _ := json.Marshal(value); return data }
