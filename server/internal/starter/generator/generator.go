// Package generator is development tooling. It has no database or HTTP dependencies.
package generator

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/format"
	"html"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modulecontract"
)

//go:embed templates/*
var templates embed.FS

func digest(data []byte) string     { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func jsonFile(v interface{}) []byte { b, _ := json.MarshalIndent(v, "", "  "); return append(b, '\n') }

func Render(m modulecontract.Manifest) (map[string][]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	funcs := template.FuncMap{"titles": func(m modulecontract.Manifest, detail bool) map[string]string {
		zh, en := m.Locales["zh-CN"].Label, m.Locales["en-US"].Label
		if detail {
			zh += "详情"
			en += " details"
		} else {
			zh += "管理"
		}
		return map[string]string{"zh-CN": zh, "en-US": en}
	}, "fieldNames": func(fields []modulecontract.Field) []string {
		names := []string{}
		for _, field := range fields {
			names = append(names, field.Name)
		}
		return names
	}, "json": func(value any) string { data, _ := json.Marshal(value); return string(data) }, "column": func(name string) string {
		switch name {
		case "createdAt":
			return "created_at"
		case "updatedAt":
			return "updated_at"
		default:
			return name
		}
	}, "has": func(list []string, value string) bool {
		for _, item := range list {
			if item == value {
				return true
			}
		}
		return false
	}, "pageName": func(s string) string { return "Starter" + strings.ToUpper(s[:1]) + s[1:] }, "quote": strconv.Quote, "html": html.EscapeString, "defaultValue": func(f modulecontract.Field) string {
		switch f.Type {
		case "integer":
			return strconv.FormatInt(*f.Minimum, 10)
		case "boolean":
			return "false"
		default:
			if len(f.Enum) > 0 {
				return strconv.Quote(f.Enum[0])
			}
			return `""`
		}
	}}
	paths := map[string]string{
		"permissions.go": "server/internal/starter/modules/" + m.Name + "/permissions.go",
		"service.go":     "server/internal/starter/modules/" + m.Name + "/service.go",
		"http.go":        "server/internal/starter/modules/" + m.Name + "/http.go",
		"migration.sql":  "server/internal/starter/migrate/sql/" + m.Migration + ".sql",
		"api.js":         "web/src/api/starter/generated/" + m.Name + ".js",
		"descriptor.js":  "web/src/starter/modules/" + m.Name + "/index.js",
		"view.vue":       "web/src/view/starter/generated/" + m.Name + ".vue",
	}
	files := map[string][]byte{}
	for name, path := range paths {
		raw, err := templates.ReadFile("templates/" + name + ".tmpl")
		if err != nil {
			return nil, err
		}
		base := template.New(name).Funcs(funcs)
		if name == "view.vue" {
			base = base.Delims("[[", "]]")
		}
		t, err := base.Parse(string(raw))
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err = t.Execute(&b, m); err != nil {
			return nil, err
		}
		data := b.Bytes()
		if strings.HasSuffix(path, ".go") {
			data, err = format.Source(data)
			if err != nil {
				return nil, fmt.Errorf("invalid rendered %s: %w", path, err)
			}
		}
		files[path] = data
	}
	files["contracts/modules/"+m.Name+".json"] = m.Canonical()
	files["contracts/seeds/"+m.Name+".json"] = jsonFile(modulecontract.SeedFor(m))
	return files, nil
}

// Generate reserves a new directory exclusively. It never installs files in an app.
// All ancestors must already exist and be real directories, not symbolic links.
func Generate(m modulecontract.Manifest, out string) (err error) {
	files, err := Render(m)
	if err != nil {
		return err
	}
	absolute, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	parent := filepath.Dir(absolute)
	for p := parent; ; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("output ancestors must be real directories")
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	if err = os.Mkdir(absolute, 0700); err != nil {
		return fmt.Errorf("output must not exist: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(absolute)
		}
	}()
	receipt := modulecontract.Bundle{Format: "starter-bundle/v4", Generator: "startergen/v4", ManifestSHA256: digest(m.Canonical()), Files: map[string]string{}}
	write := func(path string, data []byte) error {
		target := filepath.Join(absolute, path)
		if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		f, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(data)
		closeErr := f.Close()
		if e != nil {
			return e
		}
		return closeErr
	}
	if err = write("manifest.json", m.Canonical()); err != nil {
		return err
	}
	for path, data := range files {
		receipt.Files[path] = digest(data)
		if err = write("files/"+path, data); err != nil {
			return err
		}
	}
	return write("bundle.json", jsonFile(receipt))
}
