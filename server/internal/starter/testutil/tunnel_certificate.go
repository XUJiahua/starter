package testutil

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
	"sync"
	"testing"
	"time"
)

// TunnelCertificate returns a fresh self-signed loopback certificate. It is
// trusted only through the returned pool, never by the process trust store.
func TunnelCertificate(t *testing.T) (tls.Certificate, []byte, *x509.CertPool) {
	t.Helper()
	cert, raw, roots, e := loopbackCertificate(time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	return cert, raw, roots
}

func loopbackCertificate(validity time.Duration) (tls.Certificate, []byte, *x509.CertPool, error) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return tls.Certificate{}, nil, nil, e
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(17), Subject: pkix.Name{CommonName: "task-loopback-only"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(validity), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		return tls.Certificate{}, nil, nil, e
	}
	parsed, e := x509.ParseCertificate(der)
	if e != nil {
		return tls.Certificate{}, nil, nil, e
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), roots, nil
}

var processTrust struct {
	once sync.Once
	cert tls.Certificate
	pem  []byte
	err  error
	used bool
}

func processCertificate() (tls.Certificate, []byte, error) {
	processTrust.once.Do(func() {
		processTrust.cert, processTrust.pem, _, processTrust.err = loopbackCertificate(24 * time.Hour)
	})
	return processTrust.cert, processTrust.pem, processTrust.err
}

// RunWithProcessTrust runs a test binary whose operating system trust store is
// replaced by one process-wide loopback certificate. Starter has no CA file
// option, so in-process edge agents can only trust a local control server via
// the OS store. Go reads SSL_CERT_FILE once, on the first system-root TLS
// verification, so this must be called from TestMain before m.Run. It applies to
// Linux/BSD trust loading; other platforms ignore SSL_CERT_FILE.
func RunWithProcessTrust(m *testing.M) int {
	_, raw, e := processCertificate()
	if e != nil {
		fmt.Fprintln(os.Stderr, "process trust certificate unavailable")
		return 1
	}
	dir, e := os.MkdirTemp("", "starter-process-trust-")
	if e != nil {
		fmt.Fprintln(os.Stderr, "process trust directory unavailable")
		return 1
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "roots.pem")
	if e = os.WriteFile(path, raw, 0600); e != nil {
		fmt.Fprintln(os.Stderr, "process trust file unavailable")
		return 1
	}
	// The private directory replaces host CA directories in the test trust set.
	if os.Setenv("SSL_CERT_FILE", path) != nil || os.Setenv("SSL_CERT_DIR", dir) != nil {
		fmt.Fprintln(os.Stderr, "process trust environment unavailable")
		return 1
	}
	processTrust.used = true
	return m.Run()
}

// ProcessTrustedCertificate returns the loopback certificate trusted by the
// process OS trust store installed by RunWithProcessTrust, plus its PEM and an
// explicit pool for test clients that set RootCAs themselves.
func ProcessTrustedCertificate(t *testing.T) (tls.Certificate, []byte, *x509.CertPool) {
	t.Helper()
	if !processTrust.used {
		t.Fatal("ProcessTrustedCertificate requires TestMain to call testutil.RunWithProcessTrust")
	}
	cert, raw, e := processCertificate()
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		t.Fatal("process trust certificate invalid")
	}
	return cert, raw, roots
}
