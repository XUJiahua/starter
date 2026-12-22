package display

import (
	"context"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
)

func TestOwnersResolveOnlyEnabledTenantMembersByDisplaySnapshot(t *testing.T) {
	db := testutil.Open(t)
	for _, statement := range []string{
		"CREATE TABLE starter_accounts (id TEXT PRIMARY KEY, display_name TEXT, enabled BOOLEAN, deleted_at TIMESTAMP)",
		"CREATE TABLE starter_tenant_members (tenant_id TEXT, account_id TEXT, enabled BOOLEAN, UNIQUE(tenant_id,account_id))",
		"INSERT INTO starter_accounts VALUES ('a','Alice',TRUE,NULL),('b',NULL,TRUE,NULL),('c','Carol',TRUE,NULL),('d','Dave',FALSE,NULL),('e','Eve',TRUE,NULL)",
		"INSERT INTO starter_tenant_members VALUES ('alpha','a',TRUE),('alpha','b',TRUE),('alpha','c',FALSE),('beta','c',TRUE),('alpha','d',TRUE),('alpha','e',TRUE)",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if db.Exec("INSERT INTO starter_accounts(id,display_name,enabled) VALUES ('e','duplicate',TRUE)").Error == nil {
		t.Fatal("duplicate identity accepted")
	}

	got, err := Owners(context.Background(), db, "alpha", []string{"gva:a", "gva:b", "gva:c", "gva:d", "gva:e", "gva:z", "gva:a"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Owner{
		"gva:a": {Name: "Alice"}, // enabled member
		"gva:b": {Name: ""},      // member without nickname: never the username
		"gva:c": {Former: true},  // revoked here, member elsewhere: no cross-tenant name
		"gva:d": {Former: true},  // disabled account
		"gva:e": {Name: "Eve"},   // ambiguous account rows: no arbitrary name
		"gva:z": {Former: true},  // unknown subject
	}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for subject, owner := range want {
		if got[subject] != owner {
			t.Fatalf("%s: got %+v want %+v", subject, got[subject], owner)
		}
	}
	// The member page names disabled memberships it already lists; records still show them as former.
	members, err := Members(context.Background(), db, "alpha", []string{"gva:c", "gva:d"})
	if err != nil || members["gva:c"] != (Owner{Name: "Carol"}) || members["gva:d"] != (Owner{Former: true}) {
		t.Fatal(members, err)
	}
	for _, owner := range got {
		if owner.Name == "alice-login" || owner.Name == "bob-login" {
			t.Fatal("username leaked")
		}
	}
}
