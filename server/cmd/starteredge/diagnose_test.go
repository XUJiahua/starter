package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
)

func TestDiagnoseCommandNeedsNoRuntimeCredentialAndNeverEchoesInputErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())
	dir := t.TempDir()
	cfg := edge.Config{ControlURL: "https://control.invalid", CredentialFile: filepath.Join(dir, "not-registered.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{port}}}}
	b, _ := json.Marshal(cfg)
	file := filepath.Join(dir, "edge.json")
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := diagnoseCommand([]string{"-config", file, "-target", server.URL}, &output); err != nil {
		t.Fatal(err)
	}
	var report edge.Diagnosis
	if err := json.Unmarshal(output.Bytes(), &report); err != nil || !report.Reachable || report.HTTPStatus != 401 || report.Online != nil || report.Healthy != nil {
		t.Fatal("CLI did not report limited reachability")
	}
	if _, err := os.Stat(cfg.CredentialFile); !os.IsNotExist(err) {
		t.Fatal("diagnose read or created credentials")
	}
	output.Reset()
	if err := diagnoseCommand([]string{"-config", file, "-target", "http://user:private-marker@target.invalid"}, &output); err == nil || strings.Contains(err.Error(), "private-marker") || strings.Contains(output.String(), "private-marker") {
		t.Fatal("CLI input failure leaked input")
	}
	output.Reset()
	if err := diagnoseCommand([]string{"-config", "private-path-marker"}, &output); err == nil || strings.Contains(output.String(), "private-path-marker") {
		t.Fatal("CLI config failure leaked path")
	}
}
