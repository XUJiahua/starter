package main

import (
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitOnlyOnceAndNoRetiredOfflineAuthorization(t *testing.T) {
	root := t.TempDir()
	t.Setenv("STARTER_DATABASE_DSN", filepath.Join(root, "identity.sqlite"))
	t.Setenv("STARTER_INIT_TEST_PASSWORD", "cli-test-only-temporary-password")
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	out, e := os.CreateTemp(root, "reports")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	os.Stdout = out
	invoke := func(command string, args ...string) error {
		os.Args = append([]string{"starterctl", command, "-driver", "sqlite"}, args...)
		return run()
	}
	if e = invoke("install"); e != nil {
		t.Fatal(e)
	}
	if e = invoke("init", "-username", "firstadmin", "-display-name", "First"); e == nil {
		t.Fatal("missing password source accepted")
	}
	args := []string{"-username", "firstadmin", "-display-name", "First", "-password-env", "STARTER_INIT_TEST_PASSWORD"}
	if e = invoke("init", args...); e != nil {
		t.Fatal(e)
	}
	if e = invoke("init", args...); e == nil {
		t.Fatal("reinitialization accepted")
	}
	for _, command := range testutil.RetiredCommands(t) {
		if e = invoke(command); e == nil {
			t.Fatalf("retired command accepted %s", command)
		}
	}
	if e = out.Sync(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(out.Name())
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(raw), `"nextAction":"changePassword"`) || strings.Contains(string(raw), os.Getenv("STARTER_INIT_TEST_PASSWORD")) {
		t.Fatal("init output leaked secret or lost next action")
	}
}
