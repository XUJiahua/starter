package listquery

import (
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"gorm.io/gorm"
	"testing"
)

var spec = Spec{Search: []string{"name"}, Sort: map[string]string{"id": "id", "name": "name"}, Filters: map[string]Filter{"enabled": {Column: "enabled", Kind: "boolean"}, "status": {Column: "status", Kind: "enum", Values: []string{"open", "constructor"}}}}

func TestParserRejectsUnknownDuplicateAndOutOfBoundsQuery(t *testing.T) {
	for _, raw := range []string{"owner=forged", "q=a&q=b", "sort=name%20DESC", "direction=ASC", "limit=101", "offset=-1", "q=%FF", "q=%0A", "filter.enabled=1", "filter.status=unknown", "filter.owner=forged", "bad%key=x"} {
		if _, err := Parse(raw, spec); err != ErrInvalid {
			t.Fatalf("accepted %s", raw)
		}
	}
	if q, err := Parse("filter.enabled=false&filter.status=constructor&sort=name&direction=desc", spec); err != nil || q.Filters["enabled"] != "false" {
		t.Fatal(q, err)
	}
}

type record struct {
	ID, Name, Tenant, Owner, Status string
	Enabled                         bool
}

func (record) TableName() string { return "query_records" }
func TestScopeFiltersTieBreakerAndLiteralSearchPrecedeLimit(t *testing.T) {
	db := testutil.Open(t)
	var err error
	if err = db.Exec("CREATE TABLE query_records(id TEXT PRIMARY KEY,name TEXT,tenant TEXT,owner TEXT,status TEXT,enabled BOOLEAN)").Error; err != nil {
		t.Fatal(err)
	}
	rows := []record{{"01", "Tie", "alpha", "alice", "open", true}, {"02", "Tie", "alpha", "alice", "open", true}, {"03", "Tie", "alpha", "alice", "open", true}, {"04", "Tie", "beta", "alice", "open", true}, {"05", "Tie", "alpha", "bob", "open", true}, {"06", "Literal %_", "alpha", "alice", "constructor", false}}
	if err = db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	base := func() *gorm.DB { return db.Where("tenant=? AND owner=?", "alpha", "alice") }
	page, meta, err := Page[record](base(), Query{Limit: 2, Sort: "name", Filters: map[string]string{"enabled": "true"}}, spec)
	if err != nil || len(page) != 2 || page[0].ID != "01" || !meta.HasMore || meta.Count != 3 || meta.CountCapped {
		t.Fatal(page, meta, err)
	}
	page, meta, err = Page[record](base(), Query{Limit: 2, Offset: 2, Sort: "name", Filters: map[string]string{"enabled": "true"}}, spec)
	if err != nil || len(page) != 1 || page[0].ID != "03" || meta.HasMore || meta.Count != 3 {
		t.Fatal(page, meta, err)
	}
	// The count honors the caller's scope and filters and stops at the limit.
	capped := spec
	capped.CountLimit = 2
	_, meta, err = Page[record](base(), Query{Limit: 1, Sort: "name", Filters: map[string]string{"enabled": "true"}}, capped)
	if err != nil || meta.Count != 2 || !meta.CountCapped {
		t.Fatal(meta, err)
	}
	_, meta, err = Page[record](db.Where("tenant=? AND owner=?", "beta", "nobody"), Query{Limit: 20}, spec)
	if err != nil || meta.Count != 0 || meta.CountCapped {
		t.Fatal(meta, err)
	}
	page, _, err = Page[record](base(), Query{Limit: 20, Q: "%_"}, spec)
	if err != nil || len(page) != 1 || page[0].ID != "06" {
		t.Fatal(page, err)
	}
}

func TestDeclaredKeywordColumnIsQuotedAndSearchIsCaseSensitive(t *testing.T) {
	db := testutil.Open(t)
	if err := db.Exec(`CREATE TABLE quoted_records(id TEXT PRIMARY KEY,"current_user" TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("quoted_records").Create(map[string]any{"id": "one", "current_user": "Needle %_!"}).Error; err != nil {
		t.Fatal(err)
	}
	spec := Spec{Search: []string{"current_user"}, Sort: map[string]string{"id": "id"}}
	type row struct {
		ID          string
		CurrentUser string
	}
	rows, _, err := Page[row](db.Table("quoted_records"), Query{Limit: 20, Q: "Needle %_!"}, spec)
	if err != nil || len(rows) != 1 || rows[0].CurrentUser != "Needle %_!" {
		t.Fatal(rows, err)
	}
	rows, _, err = Page[row](db.Table("quoted_records"), Query{Limit: 20, Q: "needle"}, spec)
	if err != nil || len(rows) != 0 {
		t.Fatal("search must have identical case-sensitive semantics", rows, err)
	}
}
