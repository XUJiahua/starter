package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/listquery"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
)

// Additional query coverage; the original policy matrices remain intact.
func TestBuiltinProductQueries(t *testing.T) {
	for _, module := range []string{"projects", "attachments"} {
		t.Run(module, func(t *testing.T) {
			f := attachmentSetup(t)
			ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: f.subjects[0]})
			peer := identity.WithPrincipal(context.Background(), identity.Principal{Subject: f.subjects[1]})
			create := func(ctx context.Context, tenant, name string) {
				if module == "projects" {
					_, err := projects.New(f.db).Create(ctx, tenant, name)
					mustAdmin(t, err)
				} else {
					_, err := attachments.New(f.db).Upload(ctx, tenant, name, []byte("query fixture"))
					mustAdmin(t, err)
				}
			}
			for i := 0; i < 65; i++ {
				create(ctx, "alpha", fmt.Sprintf("Query %02d", i))
			}
			create(peer, "alpha", "Query peer")
			create(ctx, "beta", "Query foreign")
			field := "title"
			if module == "attachments" {
				field = "name"
			}
			path := "/starter/tenants/alpha/" + module
			for _, query := range []string{"?sort=ownerId", "?ownerId=forged", "?tenant=beta", "?filter.enabled=true", "?q=a&q=b", "?direction=DESC", "?offset=100001"} {
				f.call(t, 0, "GET", path+query, "", 400)
			}
			f.call(t, -1, "GET", path+"?q=Query", "", 401)
			f.call(t, 3, "GET", path+"?q=Query", "", 403)
			for _, offset := range []int{0, 20, 60} {
				response := f.call(t, 0, "GET", fmt.Sprintf("%s?q=Query&sort=%s&direction=desc&offset=%d", path, field, offset), "", 200)
				var body struct {
					Data []map[string]any `json:"data"`
					Meta listquery.Meta   `json:"meta"`
				}
				mustAdmin(t, json.Unmarshal(response.Body.Bytes(), &body))
				expected := 20
				if offset == 60 {
					expected = 5
				}
				if len(body.Data) != expected || body.Meta.HasMore != (offset < 60) || body.Meta.Offset != offset || body.Meta.Limit != 20 {
					t.Fatal("wrong authorized page", body)
				}
				for _, row := range body.Data {
					if row["ownerId"] != f.subjects[0] || row["tenantId"] != "alpha" {
						t.Fatal("query leaked owner or tenant", row)
					}
				}
				if body.Data[0][field] != fmt.Sprintf("Query %02d", 64-offset) {
					t.Fatal("sort not applied before pagination", body.Data[0])
				}
			}
			// Service entry points enforce the same allowlist and Decision ceiling.
			query := listquery.Query{Limit: 1, Q: "peer"}
			if module == "projects" {
				rows, meta, err := projects.New(f.db).Query(ctx, "alpha", query)
				mustAdmin(t, err)
				if len(rows) != 0 || meta.HasMore {
					t.Fatal("service owner ceiling")
				}
			} else {
				rows, meta, err := attachments.New(f.db).Query(ctx, "alpha", query)
				mustAdmin(t, err)
				if len(rows) != 0 || meta.HasMore {
					t.Fatal("service owner ceiling")
				}
			}
		})
	}
}
