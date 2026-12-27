package oidcauth

import (
	"os"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
)

// In-process edge agents verify the control server against the OS trust store.
func TestMain(m *testing.M) { os.Exit(testutil.RunWithProcessTrust(m)) }
