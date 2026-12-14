package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

func TestAgentBuildFormatterIsSingleCanonicalEncodingWithoutDatabase(t *testing.T) {
	t.Setenv("STARTER_DATABASE_DSN", "")
	info := testfixture.AgentBuild()
	args := []string{"-revision", info.Revision, "-source-hash", info.SourceHash, "-build-id", info.BuildID}
	var out bytes.Buffer
	if err := agentBuildStamp(args, &out); err != nil || out.String() != agentmeta.IdentityStamp(info)+"\n" {
		t.Fatal("formatter differs from canonical encoder")
	}
	for _, bad := range [][]string{nil, append(append([]string{}, args...), "unexpected"), {"-revision", "private-invalid-marker"}, append(append([]string{}, args...), "-unknown", "private-invalid-marker")} {
		out.Reset()
		err := agentBuildStamp(bad, &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-invalid-marker") {
			t.Fatal("invalid metadata accepted or exposed")
		}
	}
}
