package modules

import (
	"slices"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"
	"gorm.io/gorm"
)

func TestInstalledModulesShareCatalogRoutesAndStorage(t *testing.T) {
	names := Names()
	if !slices.Contains(names, workorders.Spec.ID) {
		t.Fatal("workorders missing from production registry")
	}
	tables, err := Tables(names)
	if err != nil || len(tables) != len(names) {
		t.Fatalf("installed tables %v: %v", tables, err)
	}
	for i, name := range names {
		if tables[i] != "starter_"+name {
			t.Fatalf("wrong relation %q for %q", tables[i], name)
		}
		count := 0
		for _, spec := range Catalog().Modules {
			if spec.ID == name {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("%s occurs %d times in catalog", name, count)
		}
		if routes, err := Routes(&gorm.DB{}, []string{name}); err != nil || len(routes) == 0 {
			t.Fatalf("%s routes: %v", name, err)
		}
	}
	for _, invalid := range [][]string{{"not-installed"}, {names[0], names[0]}} {
		if _, err := Tables(invalid); err == nil {
			t.Errorf("accepted tables for %v", invalid)
		}
		if _, err := Routes(nil, invalid); err == nil {
			t.Errorf("accepted routes for %v", invalid)
		}
	}
	if routes, err := Routes(nil, nil); err != nil || len(routes) != 0 {
		t.Fatalf("unexpected module enabled: %v", err)
	}
}
