package main

import (
	"context"
	"errors"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"gorm.io/gorm"
)

func agentCatalogue(ctx context.Context, db *gorm.DB, path, sha string, apply, ack bool) (tunnel.AgentCatalogPlan, error) {
	rejected := errors.New("agent catalogue input or operation rejected")
	catalog, err := agentartifact.LoadCatalogFile(path)
	if err != nil {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	if apply {
		return tunnel.ApplyAgentCatalog(ctx, db, catalog, sha, ack)
	}
	return tunnel.PlanAgentCatalog(ctx, db, catalog)
}
