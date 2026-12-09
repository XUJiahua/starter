package verifier

import (
	"encoding/json"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/generator"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modulecontract"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func candidateFor(t *testing.T) string {
	t.Helper()
	m, err := modulecontract.Read("../../../../contracts/modules/workorders.json")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "candidate")
	if err = generator.Generate(m, out); err != nil {
		t.Fatal(err)
	}
	return out
}
func TestCandidateReceiptIsNotAnAllowlist(t *testing.T) {
	for _, kind := range []string{"hash", "missing", "extra", "symlink", "core overwrite"} {
		t.Run(kind, func(t *testing.T) {
			root := candidateFor(t)
			if _, err := load(root); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, "files/server/internal/starter/modules/workorders/service.go")
			switch kind {
			case "hash":
				if err := os.WriteFile(file, []byte("tampered"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			case "extra":
				if err := os.WriteFile(filepath.Join(root, "extra"), []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Rename(file, file+".bak"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(file+".bak", file); err != nil {
					t.Fatal(err)
				}
			case "core overwrite":
				raw, err := os.ReadFile(filepath.Join(root, "bundle.json"))
				if err != nil {
					t.Fatal(err)
				}
				var receipt modulecontract.Bundle
				if err = json.Unmarshal(raw, &receipt); err != nil {
					t.Fatal(err)
				}
				delete(receipt.Files, "server/internal/starter/modules/workorders/service.go")
				receipt.Files["server/middleware/starter_identity.go"] = hash([]byte("forged"))
				raw, _ = json.Marshal(receipt)
				if err = os.WriteFile(filepath.Join(root, "bundle.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := load(root); err == nil {
				t.Fatal("unsafe candidate accepted")
			}
		})
	}
}

func TestRuntimeImportBoundary(t *testing.T) {
	for _, name := range []string{"github.com/flipped-aurora/gin-vue-admin/server/global", "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/generator", "github.com/flipped-aurora/gin-vue-admin/server/model/system/request", "github.com/gin-gonic/gin", "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"} {
		data := []byte("package candidate\nimport " + strconv.Quote(name))
		if err := checkImports("server/internal/starter/modules/demo/service.go", data); err == nil {
			t.Fatalf("forbidden import accepted: %s", name)
		}
	}
}

func TestRejectV1BundleWithRegenerationMessage(t *testing.T) {
	root := candidateFor(t)
	path := filepath.Join(root, "bundle.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var receipt modulecontract.Bundle
	if err = json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	receipt.Format = "starter-bundle/v1"
	receipt.Generator = "startergen/v1"
	raw, _ = json.Marshal(receipt)
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = load(root); err == nil || !strings.Contains(err.Error(), "regenerate with startergen/v5") {
		t.Fatal(err)
	}
}
