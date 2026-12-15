package tunnel

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Runtime catalogue construction must match the complete frozen bundle set
// against the stopped-operator database revision and the current control build.
var ErrCatalogRuntimeUnavailable = errors.New("configured agent catalogue unavailable or mismatched")

type agentCatalogState struct {
	ID               int
	Revision         int64
	Digest, Manifest string
	UpdatedAt        *time.Time
}

func (agentCatalogState) TableName() string { return "starter_tunnel_agent_catalog" }

type AgentCatalogPlan struct {
	Format          string `json:"format"`
	SHA256          string `json:"sha256"`
	Revision        int64  `json:"revision"`
	CatalogDigest   string `json:"catalogDigest"`
	Bundles         int    `json:"bundles"`
	AppliedRevision int64  `json:"appliedRevision,omitempty"`
}

func readAgentCatalog(tx *gorm.DB, locked bool) (agentCatalogState, error) {
	var state agentCatalogState
	q := tx.Where("id=1")
	if locked {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Take(&state).Error; err != nil {
		return state, ErrSchema
	}
	if state.Revision == 0 {
		if state.Digest != "" || state.Manifest != "[]" || state.UpdatedAt != nil {
			return state, ErrSchema
		}
	} else {
		digest, err := agentartifact.InspectCatalogManifest([]byte(state.Manifest))
		if err != nil || state.Revision < 0 || state.UpdatedAt == nil || state.Digest != digest {
			return state, ErrSchema
		}
	}
	return state, nil
}
func catalogPlan(state agentCatalogState, catalog *agentartifact.Catalog) (AgentCatalogPlan, error) {
	if catalog == nil || !agentmeta.Digest(catalog.Digest(), 32) || len(catalog.Descriptors()) < 1 || len(catalog.Descriptors()) > 2 {
		return AgentCatalogPlan{}, ErrInvalid
	}
	return AgentCatalogPlan{Format: "starter-agent-catalog-plan/v1", SHA256: digestJSON(struct {
		Current agentCatalogState
		Next    string
	}{state, catalog.Digest()}), Revision: state.Revision, CatalogDigest: catalog.Digest(), Bundles: len(catalog.Descriptors())}, nil
}

// Only a fully loaded opaque Catalog crosses this offline governance seam.
// Neither an exported descriptor projection nor an Agent header can stand in.
func PlanAgentCatalog(ctx context.Context, db *gorm.DB, catalog *agentartifact.Catalog) (AgentCatalogPlan, error) {
	if db == nil {
		return AgentCatalogPlan{}, ErrInvalid
	}
	var out AgentCatalogPlan
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY").Error; err != nil {
				return err
			}
		}
		state, err := readAgentCatalog(tx, false)
		if err != nil {
			return err
		}
		out, err = catalogPlan(state, catalog)
		return err
	})
	return out, err
}
func ApplyAgentCatalog(ctx context.Context, db *gorm.DB, catalog *agentartifact.Catalog, expected string, ackStopped bool) (AgentCatalogPlan, error) {
	if db == nil || !ackStopped || !agentmeta.Digest(expected, 32) {
		return AgentCatalogPlan{}, ErrInvalid
	}
	var out AgentCatalogPlan
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error {
		state, err := readAgentCatalog(tx, true)
		if err != nil {
			return err
		}
		plan, err := catalogPlan(state, catalog)
		if err != nil {
			return err
		}
		if plan.SHA256 != expected || state.Revision == math.MaxInt64 {
			return ErrConflict
		}
		if _, err = resetApprovals(tx); err != nil {
			return err
		}
		now := time.Now().UTC()
		next := state.Revision + 1
		changed := tx.Model(&agentCatalogState{}).Where("id=1 AND revision=?", state.Revision).Updates(map[string]any{"revision": next, "digest": catalog.Digest(), "manifest": string(catalog.Manifest()), "updated_at": now})
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected != 1 {
			return ErrConflict
		}
		if err = writeAudit(tx, "", "operator:starterctl", "agents.catalog.apply", plan.SHA256); err != nil {
			return err
		}
		out = plan
		out.AppliedRevision = next
		return nil
	})
	return out, err
}
func requireDefaultAgentCatalog(ctx context.Context, db *gorm.DB) error {
	state, err := readAgentCatalog(db.WithContext(ctx), false)
	if err != nil {
		return err
	}
	if state.Revision != 0 {
		return ErrCatalogRuntimeUnavailable
	}
	return nil
}
