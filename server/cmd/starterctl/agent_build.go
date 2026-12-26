package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

// A build-only formatter, before any database/config access. Release and
// acceptance fixtures use the SAME versioned Go encoder as Current/inspector.
func agentBuildStamp(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("agent-build-stamp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	revision := fs.String("revision", "", "exact source revision")
	source := fs.String("source-hash", "", "exact source fingerprint")
	build := fs.String("build-id", "", "immutable release build")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return errors.New("invalid agent build identity")
	}
	info := agentmeta.Info{Revision: *revision, SourceHash: *source, BuildID: *build, GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	if !info.Valid() {
		return errors.New("invalid agent build identity")
	}
	_, err := fmt.Fprintln(out, agentmeta.IdentityStamp(info))
	return err
}
