package agentartifact

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

func TestCatalogManifestIsFiniteCanonicalMetadataNotABundle(t *testing.T) {
	info := agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: "amd64", Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	d := Descriptor{Format: "starter-edge-artifact/v1", Filename: binaryName, Info: info, GoVersion: runtime.Version(), Size: MaxSize, SHA256: strings.Repeat("c", 64)}
	other := d
	other.Info.BuildID = "22222222-2222-4222-8222-222222222222"
	m := catalogManifest{"starter-edge-catalog/v1", []Descriptor{d, other}}
	raw, _ := json.Marshal(m)
	digest, err := InspectCatalogManifest(raw)
	if err != nil || !agentmeta.Digest(digest, 32) {
		t.Fatal("exact two times16MiB metadata bound rejected", err)
	}
	for name, change := range map[string]func(*catalogManifest){
		"unknown format":  func(m *catalogManifest) { m.Format = "unknown" },
		"empty":           func(m *catalogManifest) { m.Bundles = nil },
		"third":           func(m *catalogManifest) { m.Bundles = append(m.Bundles, d) },
		"duplicate build": func(m *catalogManifest) { m.Bundles[1] = d },
		"oversize":        func(m *catalogManifest) { m.Bundles[1].Size++ },
		"toolchain":       func(m *catalogManifest) { m.Bundles[1].GoVersion = "go1.0" },
		"traversal":       func(m *catalogManifest) { m.Bundles[1].Filename = "../starteredge" },
		"sha":             func(m *catalogManifest) { m.Bundles[1].SHA256 = "bad" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := m
			bad.Bundles = append([]Descriptor(nil), m.Bundles...)
			change(&bad)
			b, _ := json.Marshal(bad)
			if _, err := InspectCatalogManifest(b); err == nil {
				t.Fatal("invalid bounded metadata accepted")
			}
		})
	}
	for _, bad := range [][]byte{append([]byte(" "), raw...), []byte(`{"format":"starter-edge-catalog/v1","bundles":[],"unknown":true}`), make([]byte, 8193)} {
		if _, err := InspectCatalogManifest(bad); err == nil {
			t.Fatal("ambiguous/unknown/oversize manifest accepted")
		}
	}
	if c := new(Catalog); c.Digest() != "" || len(c.Descriptors()) != 0 || c.Manifest() != nil {
		t.Fatal("zero catalogue became trusted from metadata")
	}
}
