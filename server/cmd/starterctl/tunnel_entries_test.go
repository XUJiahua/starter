package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/google/uuid"
)

func TestOfflineEntryCatalogueFileContract(t *testing.T) {
	db := testutil.Open(t)
	if e := migrate.Install(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	raw, _ := json.Marshal(tunnel.EntryCatalog{ConsoleURL: "https://control.example", Entries: []tunnel.EntryDefinition{{ID: uuid.NewString(), PublicHost: "business.example"}}})
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	p, e := entryCatalogue(context.Background(), db, path, "", false, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = entryCatalogue(context.Background(), db, path, p.SHA256, true, false); e == nil {
		t.Fatal("missing stopped confirmation accepted")
	}
	if _, e = entryCatalogue(context.Background(), db, path, p.SHA256, true, true); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte(`{"consoleURL":"https://control.example","entries":[],"entries":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = entryCatalogue(context.Background(), db, path, "", false, false); e == nil {
		t.Fatal("duplicate fields accepted")
	}
}
