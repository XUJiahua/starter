package generator

import (
	"bytes"
	"github.com/XUJiahua/starter/server/internal/starter/modulecontract"
	"os"
	"path/filepath"
	"testing"
)

func TestDeterministicAndNoClobber(t *testing.T) {
	m, err := modulecontract.Read("../../../../contracts/modules/workorders.json")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, out := range []string{a, b} {
		if err := Generate(m, out); err != nil {
			t.Fatal(err)
		}
	}
	err = filepath.WalkDir(a, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(a, path)
		x, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		y, err := os.ReadFile(filepath.Join(b, rel))
		if err != nil {
			return err
		}
		if !bytes.Equal(x, y) {
			t.Errorf("nondeterministic: %s", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(a, "bundle.json"))
	if err := Generate(m, a); err == nil {
		t.Fatal("overwrote existing candidate")
	}
	after, _ := os.ReadFile(filepath.Join(a, "bundle.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("failed generation changed target")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(a, link); err != nil {
		t.Fatal(err)
	}
	if err := Generate(m, filepath.Join(link, "child")); err == nil {
		t.Fatal("accepted symlink ancestor")
	}
	if _, err := os.Stat(filepath.Join(a, "child")); !os.IsNotExist(err) {
		t.Fatal("symlink target mutated")
	}
	m.Name = "../unsafe"
	if err := Generate(m, filepath.Join(root, "invalid")); err == nil {
		t.Fatal("invalid manifest accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "invalid")); !os.IsNotExist(err) {
		t.Fatal("invalid generation left output")
	}
}
