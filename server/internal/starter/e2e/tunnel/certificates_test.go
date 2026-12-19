package main

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func parseCertificateFile(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read certificate: %v", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("invalid PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	return cert
}

func TestCertificatesDefaultAndExplicitValidity(t *testing.T) {
	for _, tc := range []struct {
		name      string
		json      string
		wantHours int
	}{
		{name: "default", json: ``, wantHours: 12},
		{name: "explicit168", json: `,"validityHours":168`, wantHours: 168},
		{name: "explicit12", json: `,"validityHours":12`, wantHours: 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "certs")
			configJSON := `{"mode":"certificates","directory":` + mustJSON(t, dir) + `,"names":["control.example.test","edge.example.test","127.0.0.1"]` + tc.json + `}`
			c, err := decodeFixtureConfig(strings.NewReader(configJSON))
			if err != nil {
				t.Fatalf("decode valid certificate config: %v", err)
			}
			before := time.Now()
			oldStdout := os.Stdout
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			os.Stdout = w
			genErr := certificates(c)
			_ = w.Close()
			os.Stdout = oldStdout
			out, readErr := io.ReadAll(r)
			_ = r.Close()
			if genErr != nil || readErr != nil {
				t.Fatalf("generate certificates: %v / %v", genErr, readErr)
			}
			var feedback struct {
				Status        string `json:"status"`
				Names         int    `json:"names"`
				ValidityHours int    `json:"validityHours"`
				NotBefore     string `json:"notBefore"`
				NotAfter      string `json:"notAfter"`
			}
			if err := json.Unmarshal(out, &feedback); err != nil {
				t.Fatalf("decode producer feedback: %v", err)
			}
			ca := parseCertificateFile(t, filepath.Join(dir, "ca.crt"))
			leaf := parseCertificateFile(t, filepath.Join(dir, "server.crt"))
			if !ca.IsCA || leaf.IsCA {
				t.Fatal("certificate class mismatch")
			}
			if err := leaf.CheckSignatureFrom(ca); err != nil {
				t.Fatalf("leaf is not signed by CA: %v", err)
			}
			for _, name := range []string{"control.example.test", "edge.example.test", "127.0.0.1"} {
				if err := leaf.VerifyHostname(name); err != nil {
					t.Fatalf("leaf SAN missing %s: %v", name, err)
				}
			}
			if !leaf.NotBefore.Equal(ca.NotBefore) || !leaf.NotAfter.Equal(ca.NotAfter) {
				t.Fatal("CA and leaf must share the exact validity window")
			}
			if leaf.NotAfter.After(ca.NotAfter) {
				t.Fatal("leaf expires after its CA")
			}
			wantWindow := time.Duration(tc.wantHours) * time.Hour
			if got := ca.NotAfter.Sub(ca.NotBefore); got != wantWindow {
				t.Fatalf("certificate window = %s, want %s", got, wantWindow)
			}
			if ca.NotBefore.After(before) || ca.NotAfter.Before(before.Add(wantWindow-time.Minute-time.Second)) || ca.NotAfter.After(time.Now().Add(wantWindow+time.Second)) {
				t.Fatalf("certificate expiry not within requested validity (%s..%s)", ca.NotBefore, ca.NotAfter)
			}
			if feedback.Status != "created" || feedback.Names != 3 || feedback.ValidityHours != tc.wantHours {
				t.Fatalf("unexpected producer feedback: %+v", feedback)
			}
			if feedback.NotBefore != ca.NotBefore.UTC().Format(time.RFC3339) || feedback.NotAfter != ca.NotAfter.UTC().Format(time.RFC3339) {
				t.Fatal("producer feedback expiry does not match generated CA")
			}
		})
	}
}

func mustJSON(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCertificateValidityClosedAndStrictConfiguration(t *testing.T) {
	dir := t.TempDir()
	base := func(extra string) string {
		return `{"mode":"certificates","directory":` + mustJSON(t, dir) + `,"names":["control.example.test"]` + extra + `}`
	}
	for _, bad := range []struct {
		name string
		raw  string
	}{
		{"zero", base(`,"validityHours":0`)},
		{"negative", base(`,"validityHours":-1`)},
		{"fraction", base(`,"validityHours":1.5`)},
		{"string", base(`,"validityHours":"168"`)},
		{"bool", base(`,"validityHours":true`)},
		{"null", base(`,"validityHours":null`)},
		{"overmax", base(`,"validityHours":169`)},
		{"unknown_key", base(`,"validityHours":168,"unknown":true`)},
		{"non_certificate_mode", `{"mode":"frontend","directory":` + mustJSON(t, dir) + `,"names":["control.example.test"],"validityHours":12}`},
		{"trailing_json", base(`,"validityHours":12` + `}{`)},
	} {
		t.Run(bad.name, func(t *testing.T) {
			if _, err := decodeFixtureConfig(strings.NewReader(bad.raw)); err == nil {
				t.Fatal("invalid certificate fixture config accepted")
			}
		})
	}
	if _, err := decodeFixtureConfig(strings.NewReader(base(``))); err != nil {
		t.Fatalf("default certificate config rejected: %v", err)
	}
	if _, err := decodeFixtureConfig(strings.NewReader(base(`,"validityHours":168`))); err != nil {
		t.Fatalf("explicit 168h certificate config rejected: %v", err)
	}
	// Direct producer call with an invalid programmatic value must reject before creating files.
	badDir := filepath.Join(dir, "invalid")
	if err := certificates(configuration{Mode: "certificates", Directory: badDir, Names: []string{"control.example.test"}, ValidityHours: certificateValidityHours{set: true, hours: 0}}); err == nil {
		t.Fatal("direct invalid validity accepted")
	}
	if _, err := os.Stat(badDir); !os.IsNotExist(err) {
		t.Fatal("invalid certificate generation touched its output directory")
	}
}
