package edge

import (
	"crypto/x509"
	"testing"
)

// trustCertificates replaces the operating system trust store for one test.
// Production code never sets testRootCAs.
func trustCertificates(t *testing.T, certs ...*x509.Certificate) {
	t.Helper()
	pool := x509.NewCertPool()
	for _, c := range certs {
		pool.AddCert(c)
	}
	previous := testRootCAs
	testRootCAs = pool
	t.Cleanup(func() { testRootCAs = previous })
}
