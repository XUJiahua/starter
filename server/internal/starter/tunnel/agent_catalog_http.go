package tunnel

import (
	"context"
	"net/http"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
)

// This machine read supplies current operator acceptance, not business proof.
// It shares enrollment's short-request gate; deviceGate holds long-lived WSS.
func (m *Module) agentCatalog(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	select {
	case m.enrollment <- struct{}{}:
	default:
		gatewayFailure(w, ErrCapacity)
		return
	}
	// Return the slot before finish can wake Close. Early rejections
	// also own the slot, even when begin has not registered a request.
	var finish func()
	defer func() {
		<-m.enrollment
		if finish != nil {
			finish()
		}
	}()
	secret, err := machineSecret(r)
	if err != nil || r.URL.ForceQuery {
		http.Error(w, "device catalogue rejected", http.StatusUnauthorized)
		return
	}
	ctx, finish, err := m.begin(r.Context())
	if err != nil {
		gatewayFailure(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	guard, err := socketGuard(ctx, r, false)
	if err != nil {
		gatewayFailure(w, err)
		return
	}
	defer guard()
	agent, err := m.service.AuthenticateAgent(ctx, secret)
	if err != nil {
		http.Error(w, "device catalogue rejected", http.StatusUnauthorized)
		return
	}
	if err = m.service.checkCatalog(ctx, m.service.db); err != nil {
		w.Header().Set("X-Starter-Tunnel-Error", "upgrade_catalog_changed")
		http.Error(w, "upgrade_catalog_changed", http.StatusConflict)
		return
	}
	pin := m.service.catalog
	if pin == nil || pin.revision == 0 || pin.bundles == nil {
		w.Header().Set("X-Starter-Tunnel-Error", "upgrade_catalog_not_configured")
		http.Error(w, "upgrade_catalog_not_configured", http.StatusConflict)
		return
	}
	raw, err := agentartifact.EncodeCatalogResponse(agentartifact.CatalogResponse{
		Format: "starter-edge-catalog-response/v1", AgentID: agent.AgentID, Generation: agent.Generation,
		CatalogRevision: pin.revision, CatalogDigest: pin.digest, Bundles: pin.bundles.Descriptors(),
	})
	if err != nil {
		gatewayFailure(w, ErrCatalogRuntimeUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}
