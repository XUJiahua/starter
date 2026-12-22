package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
)

// Product query coverage is additional to the original customer policy matrix.
func TestCustomerProductQuery(t *testing.T) {
	f, _ := customerSetup(t)
	service := customers.New(f.db)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: f.subjects[0]})
	for i := 0; i < 65; i++ {
		_, err := service.Create(ctx, "alpha", fmt.Sprintf("Product %02d", i), "")
		mustAdmin(t, err)
	}
	_, err := service.Create(ctx, "alpha", "Literal %_", "")
	mustAdmin(t, err)
	rows, meta, err := service.Query(ctx, "alpha", customers.Query{Limit: 20, Q: "Product", Sort: "name", Direction: "desc"})
	mustAdmin(t, err)
	if len(rows) != 20 || !meta.HasMore || rows[0].Name != "Product 64" {
		t.Fatal(rows, meta)
	}
	rows, meta, err = service.Query(ctx, "alpha", customers.Query{Limit: 20, Offset: 60, Q: "Product", Sort: "name"})
	mustAdmin(t, err)
	if len(rows) != 5 || meta.HasMore || rows[0].Name != "Product 60" {
		t.Fatal(rows, meta)
	}
	rows, _, err = service.Query(ctx, "alpha", customers.Query{Limit: 20, Q: "%_"})
	mustAdmin(t, err)
	if len(rows) != 1 || rows[0].Name != "Literal %_" {
		t.Fatal(rows)
	}
	rows, meta, err = service.Query(ctx, "alpha", customers.Query{Limit: 1, Q: "Bob"})
	mustAdmin(t, err)
	if len(rows) != 0 || meta.HasMore {
		t.Fatal("foreign owner leaked", rows, meta)
	}
	for _, q := range []customers.Query{{Limit: 20, Sort: "owner_id"}, {Limit: 20, Direction: "ASC"}, {Limit: 20, Q: " padded"}, {Limit: 20, Q: "bad\n"}, {Limit: 101}, {Limit: 20, Offset: 100001}} {
		if _, _, err = service.Query(ctx, "alpha", q); err != customers.ErrInvalid {
			t.Fatal(q, err)
		}
	}
	path := customerPath("alpha", "")
	for _, query := range []string{"?sort=name%3BDROP", "?tenant=beta", "?q=a&q=b", "?direction=DESC", "?limit=-1"} {
		f.call(t, 0, "GET", path+query, "", 400)
	}
	raw := f.call(t, 0, "GET", path+"?q=Product&limit=20&offset=60&sort=name", "", 200)
	var response struct {
		Data []customers.Record `json:"data"`
		Meta customers.PageMeta `json:"meta"`
	}
	if err = json.Unmarshal(raw.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 5 || response.Meta.HasMore || response.Meta.Offset != 60 {
		t.Fatal(response)
	}
}
