package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// processTrust is the single loopback certificate trusted by this test
// process. The application has no CA file option, so tests inject trust the
// same way deployments do: SSL_CERT_FILE, which Go reads once on Linux when
// the system pool is first loaded. Servers that use any other certificate
// (for example httptest's built-in one) remain untrusted.
var processTrust struct{ certificate tls.Certificate }

func TestMain(m *testing.M) {
	os.Exit(runWithProcessTrust(m))
}

func runWithProcessTrust(m *testing.M) int {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		fmt.Fprintln(os.Stderr, "process trust key unavailable")
		return 1
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tunnel-issues-test-loopback"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		fmt.Fprintln(os.Stderr, "process trust certificate unavailable")
		return 1
	}
	dir, err := os.MkdirTemp("", "tunnel-issues-trust-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "process trust directory unavailable")
		return 1
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "ca.pem")
	if err = os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		fmt.Fprintln(os.Stderr, "process trust file unavailable")
		return 1
	}
	// SSL_CERT_DIR points at the same private directory so host CA directories
	// stay out of the test trust store.
	if err = os.Setenv("SSL_CERT_FILE", file); err != nil {
		return 1
	}
	if err = os.Setenv("SSL_CERT_DIR", dir); err != nil {
		return 1
	}
	processTrust.certificate = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return m.Run()
}
