package tunnel

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
)

// In-process edge agents verify the control server against the OS trust store.
func TestMain(m *testing.M) { os.Exit(testutil.RunWithProcessTrust(m)) }

// controlCertificate is the loopback control identity trusted by this test
// process's OS trust store.
func controlCertificate(t *testing.T) (certificate tls.Certificate, certificatePEM []byte, roots *x509.CertPool) {
	return testutil.ProcessTrustedCertificate(t)
}
