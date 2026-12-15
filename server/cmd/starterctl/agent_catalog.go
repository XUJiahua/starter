package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"gorm.io/gorm"
)

func agentCatalogue(ctx context.Context, db *gorm.DB, path, sha string, apply, ack bool) (tunnel.AgentCatalogPlan, error) {
	rejected := errors.New("agent catalogue input or operation rejected")
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0022 != 0 || before.Size() < 1 || before.Size() > 8192 {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	file, err := os.Open(path)
	if err != nil {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	raw, err := io.ReadAll(io.LimitReader(file, 8193))
	if err != nil || len(raw) > 8192 || int64(len(raw)) != before.Size() {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	real, err = filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	var input agentartifact.CatalogInput
	if httpinput.Decode(raw, &input) != nil {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	catalog, err := agentartifact.LoadCatalog(input)
	if err != nil {
		return tunnel.AgentCatalogPlan{}, rejected
	}
	if apply {
		return tunnel.ApplyAgentCatalog(ctx, db, catalog, sha, ack)
	}
	return tunnel.PlanAgentCatalog(ctx, db, catalog)
}
