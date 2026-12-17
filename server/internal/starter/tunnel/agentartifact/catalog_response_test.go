package agentartifact

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

func TestCatalogResponseExactIdentityCanonicalDigestAndBoundedDescriptors(t *testing.T) {
	info := agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: "amd64", Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	d := Descriptor{Format: "starter-edge-artifact/v1", Filename: binaryName, Info: info, GoVersion: runtime.Version(), Size: MaxSize, SHA256: strings.Repeat("c", 64)}
	other := d
	other.Info.BuildID = "22222222-2222-4222-8222-222222222222"
	manifest, _ := json.Marshal(catalogManifest{"starter-edge-catalog/v1", []Descriptor{d, other}})
	digest, err := InspectCatalogManifest(manifest)
	if err != nil {
		t.Fatal("fixture manifest invalid")
	}
	value := CatalogResponse{Format: "starter-edge-catalog-response/v1", AgentID: info.BuildID, Generation: 3, CatalogRevision: 9, CatalogDigest: digest, Bundles: []Descriptor{d, other}}
	raw, err := EncodeCatalogResponse(value)
	if err != nil {
		t.Fatal("valid two-bundle response rejected")
	}
	got, err := DecodeCatalogResponse(raw, value.AgentID, value.Generation)
	if err != nil || len(got.Bundles) != 2 || got.CatalogDigest != digest {
		t.Fatal("bounded response identity drift")
	}
	for name, change := range map[string]func(*CatalogResponse){
		"format":        func(v *CatalogResponse) { v.Format = "other" },
		"agent":         func(v *CatalogResponse) { v.AgentID = other.Info.BuildID },
		"generation":    func(v *CatalogResponse) { v.Generation++ },
		"zero revision": func(v *CatalogResponse) { v.CatalogRevision = 0 },
		"digest":        func(v *CatalogResponse) { v.CatalogDigest = strings.Repeat("e", 64) },
		"third":         func(v *CatalogResponse) { v.Bundles = append(v.Bundles, d) },
		"duplicate":     func(v *CatalogResponse) { v.Bundles[1] = d },
		"source":        func(v *CatalogResponse) { v.Bundles[1].Info.SourceHash = strings.Repeat("d", 64) },
		"sha":           func(v *CatalogResponse) { v.Bundles[0].SHA256 = "bad" },
		"size":          func(v *CatalogResponse) { v.Bundles[0].Size++ },
		"platform":      func(v *CatalogResponse) { v.Bundles[0].Info.GOARCH = "other" },
		"capability":    func(v *CatalogResponse) { v.Bundles[0].Info.Capability = "other" },
		"filename":      func(v *CatalogResponse) { v.Bundles[0].Filename = "../starteredge" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := value
			bad.Bundles = append([]Descriptor(nil), value.Bundles...)
			change(&bad)
			b, _ := json.Marshal(bad)
			if _, err := DecodeCatalogResponse(b, value.AgentID, value.Generation); err == nil {
				t.Fatal("forged transport metadata accepted")
			}
		})
	}
	for name, b := range map[string][]byte{
		"oversize":      bytes.Repeat([]byte("x"), CatalogResponseLimit+1),
		"unknown":       append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"secret":"private-marker"}`)...),
		"duplicate key": append([]byte(`{"agentId":"private-marker",`), raw[1:]...),
		"trailing":      append(append([]byte(nil), raw...), '\n'),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeCatalogResponse(b, value.AgentID, value.Generation); err == nil {
				t.Fatal("ambiguous response accepted")
			}
		})
	}
}
