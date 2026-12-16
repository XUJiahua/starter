package agentartifact

import (
	"bytes"
	"encoding/json"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

const CatalogResponseLimit = 8192

// CatalogResponse is transport metadata, never an opaque loaded Catalog. A
// retained response cannot authorize another operation or construct a bundle.
type CatalogResponse struct {
	Format          string       `json:"format"`
	AgentID         string       `json:"agentId"`
	Generation      int64        `json:"generation"`
	CatalogRevision int64        `json:"catalogRevision"`
	CatalogDigest   string       `json:"catalogDigest"`
	Bundles         []Descriptor `json:"bundles"`
}

func EncodeCatalogResponse(value CatalogResponse) ([]byte, error) {
	if value.Format != "starter-edge-catalog-response/v1" || !agentmeta.CanonicalUUID(value.AgentID) || value.Generation < 1 || value.CatalogRevision < 1 {
		return nil, ErrArtifact
	}
	manifest, err := json.Marshal(catalogManifest{"starter-edge-catalog/v1", value.Bundles})
	if err != nil {
		return nil, ErrArtifact
	}
	digest, err := InspectCatalogManifest(manifest)
	if err != nil || digest != value.CatalogDigest {
		return nil, ErrArtifact
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > CatalogResponseLimit {
		return nil, ErrArtifact
	}
	return raw, nil
}

func DecodeCatalogResponse(raw []byte, agentID string, generation int64) (CatalogResponse, error) {
	var value CatalogResponse
	if len(raw) < 1 || len(raw) > CatalogResponseLimit || httpinput.Decode(raw, &value) != nil || value.AgentID != agentID || value.Generation != generation {
		return CatalogResponse{}, ErrArtifact
	}
	canonical, err := EncodeCatalogResponse(value)
	if err != nil || !bytes.Equal(raw, canonical) {
		return CatalogResponse{}, ErrArtifact
	}
	return value, nil
}
