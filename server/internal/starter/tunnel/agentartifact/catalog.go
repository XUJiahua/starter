package agentartifact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

const MaxCatalogSize = 2 * MaxSize

// Reference is operator input, never an HTTP download or Agent claim. Load
// repeats the original complete descriptor/ELF/Go/stamp/SHA checks per bundle.
type Reference struct {
	Directory string         `json:"directory"`
	Info      agentmeta.Info `json:"info"`
	SHA256    string         `json:"sha256"`
}

type CatalogInput struct {
	Format   string     `json:"format"`
	Current  Reference  `json:"current"`
	Previous *Reference `json:"previous,omitempty"`
}

// Catalog owns at most two shared immutable snapshots. No mutable metadata,
// backing byte slice or caller-owned list is retained or returned.
type Catalog struct {
	bundles  [2]*Bundle
	count    int
	manifest string
	digest   string
}

func LoadCatalog(input CatalogInput) (*Catalog, error) {
	if input.Previous != nil {
		previous := *input.Previous
		input.Previous = &previous
	}
	if input.Format != "starter-edge-catalog-input/v1" || !input.Current.Info.Valid() || !agentmeta.Digest(input.Current.SHA256, 32) || input.Previous != nil && (!agentmeta.Digest(input.Previous.SHA256, 32) || !input.Previous.Info.Valid() || input.Previous.Info.BuildID == input.Current.Info.BuildID) {
		return nil, ErrArtifact
	}
	first, err := Load(input.Current.Directory, input.Current.Info)
	if err != nil {
		return nil, err
	}
	if first.Descriptor().SHA256 != input.Current.SHA256 {
		return nil, ErrArtifact
	}
	c := &Catalog{bundles: [2]*Bundle{first}, count: 1}
	if input.Previous != nil {
		previous, err := Load(input.Previous.Directory, input.Previous.Info)
		if err != nil {
			return nil, err
		}
		if previous.Descriptor().SHA256 != input.Previous.SHA256 {
			return nil, ErrArtifact
		}
		c.bundles[1] = previous
		c.count = 2
	}
	var size int64
	for n := 0; n < c.count; n++ {
		size += c.bundles[n].descriptor.Size
	}
	if size > MaxCatalogSize {
		return nil, ErrArtifact
	}
	raw, err := json.Marshal(catalogManifest{"starter-edge-catalog/v1", c.Descriptors()})
	if err != nil || len(raw) > 8192 {
		return nil, ErrArtifact
	}
	c.manifest = string(raw)
	c.digest, err = InspectCatalogManifest(raw)
	if err != nil {
		return nil, err
	}
	return c, nil
}
func (c *Catalog) Descriptors() []Descriptor {
	if c == nil || c.count < 1 || c.count > 2 {
		return nil
	}
	out := make([]Descriptor, c.count)
	for n := range out {
		out[n] = c.bundles[n].Descriptor()
	}
	return out
}
func (c *Catalog) Digest() string {
	if c == nil {
		return ""
	}
	return c.digest
}

// Manifest returns at most 8KiB of independent metadata, not executable bytes.
func (c *Catalog) Manifest() []byte {
	if c == nil || c.count < 1 || c.count > 2 {
		return nil
	}
	return []byte(c.manifest)
}

type catalogManifest struct {
	Format  string       `json:"format"`
	Bundles []Descriptor `json:"bundles"`
}

// InspectCatalogManifest validates bounded canonical metadata only. It cannot
// create a trusted Catalog or substitute for Load's actual binary validation.
func InspectCatalogManifest(raw []byte) (string, error) {
	var m catalogManifest
	if len(raw) < 1 || len(raw) > 8192 || httpinput.Decode(raw, &m) != nil || m.Format != "starter-edge-catalog/v1" || len(m.Bundles) < 1 || len(m.Bundles) > 2 {
		return "", ErrArtifact
	}
	var size int64
	seen := map[string]bool{}
	for _, d := range m.Bundles {
		if d.Format != "starter-edge-artifact/v1" || d.Filename != binaryName || !d.Info.Valid() || d.GoVersion != runtime.Version() || d.Size < 1 || d.Size > MaxSize || !agentmeta.Digest(d.SHA256, 32) || seen[d.Info.BuildID] {
			return "", ErrArtifact
		}
		seen[d.Info.BuildID] = true
		size += d.Size
	}
	canonical, err := json.Marshal(m)
	if err != nil || !bytes.Equal(raw, canonical) || size > MaxCatalogSize {
		return "", ErrArtifact
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
