package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/google/uuid"
)

// Exercise the actual CLI entry, including its completion output. Operator
// automation consumes one JSON document, without a trailing human status line.
func TestOfflineEntryCLIProducesOneJSONDocument(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STARTER_DATABASE_DSN", filepath.Join(dir, "operator.db"))
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	out, e := os.Create(filepath.Join(dir, "stdout"))
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	os.Stdout = out
	os.Args = []string{"starterctl", "install", "-driver", "sqlite"}
	main()
	path := filepath.Join(dir, "catalog.json")
	raw, _ := json.Marshal(tunnel.EntryCatalog{ConsoleURL: "https://control.example", Entries: []tunnel.EntryDefinition{{ID: uuid.NewString(), PublicHost: "business.example"}}})
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	var plan tunnel.EntryPlan
	for _, command := range []string{"tunnel-entry-plan", "tunnel-entry-apply"} {
		if e = out.Truncate(0); e != nil {
			t.Fatal(e)
		}
		if _, e = out.Seek(0, 0); e != nil {
			t.Fatal(e)
		}
		os.Args = []string{"starterctl", command, "-driver", "sqlite", "-plan", path}
		if command == "tunnel-entry-apply" {
			os.Args = append(os.Args, "-ack-stopped", "-plan-sha256", plan.SHA256)
		}
		main()
		if _, e = out.Seek(0, 0); e != nil {
			t.Fatal(e)
		}
		decoder := json.NewDecoder(out)
		if e = decoder.Decode(&plan); e != nil || len(plan.SHA256) != 64 {
			t.Fatal("missing CLI plan", e)
		}
		if e = decoder.Decode(new(any)); e != io.EOF {
			t.Fatal("CLI output contains more than one JSON document", e)
		}
	}
}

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
