package tunnel

import (
	"context"
	"net/http"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"gorm.io/gorm"
)

// Frozen once at construction, never refreshed from a header, mutable descriptor
// projection or live directory. The same private pin is shared by Service/Module.
type runtimeAgentCatalog struct {
	current          agentmeta.Info
	bundles          *agentartifact.Catalog
	revision         int64
	digest, manifest string
}

func loadRuntimeAgentCatalog(ctx context.Context, db *gorm.DB, options ModuleOptions) (*runtimeAgentCatalog, error) {
	state, err := readAgentCatalog(db.WithContext(ctx), false)
	if err != nil {
		return nil, err
	}
	pin := &runtimeAgentCatalog{current: options.Build, manifest: "[]"}
	if options.AgentCatalog == nil {
		if state.Revision != 0 {
			return nil, ErrCatalogRuntimeUnavailable
		}
		return pin, nil
	}
	catalog := options.AgentCatalog
	if catalog.Current() == nil || catalog.Current().Descriptor().Info != options.Build || state.Revision < 1 || state.Digest != catalog.Digest() || state.Manifest != string(catalog.Manifest()) {
		return nil, ErrCatalogRuntimeUnavailable
	}
	pin.bundles = catalog
	pin.revision = state.Revision
	pin.digest = state.Digest
	pin.manifest = state.Manifest
	return pin, nil
}
func (c *runtimeAgentCatalog) accepts(h agentmeta.Hello) bool {
	if c == nil {
		return false
	}
	if c.bundles == nil {
		return h.Compatible(c.current)
	}
	return h.Valid() && c.bundles.Bundle(h.Info) != nil
}
func (c *runtimeAgentCatalog) readHello(headers http.Header) (agentmeta.Hello, error) {
	if c.bundles == nil {
		h, err := agentmeta.ReadHello(headers, c.current)
		if err != nil {
			return agentmeta.Hello{}, err
		}
		h.Info = c.current
		return h, nil
	}
	// At most two exact decodes against original fully validated immutable bundles.
	for _, d := range c.bundles.Descriptors() {
		if h, e := agentmeta.ReadHello(headers, d.Info); e == nil {
			h.Info = d.Info
			return h, nil
		}
	}
	return agentmeta.Hello{}, agentmeta.ErrMetadata
}
func (s *Service) catalogPin() (int64, string, string) {
	if s.catalog == nil {
		return 0, "", "[]"
	}
	return s.catalog.revision, s.catalog.digest, s.catalog.manifest
}
func (s *Service) checkCatalog(ctx context.Context, tx *gorm.DB) error {
	state, err := readAgentCatalog(tx.WithContext(ctx), false)
	if err != nil {
		return err
	}
	revision, digest, manifest := s.catalogPin()
	if state.Revision != revision || state.Digest != digest || state.Manifest != manifest {
		return ErrAdmissionChanged
	}
	return nil
}
func (m *Module) acceptsBinding(b connectionBinding) bool {
	return m.service.catalog != nil && b.CatalogRevision == m.service.catalog.revision && m.service.catalog.accepts(b.Hello)
}

// SQL is outside the Connections mutex, after the audited transaction commits.
// Publication remains a nonce/generation/revision CAS; a later offline change
// cannot grant business access (every business/health final fence rechecks DB).
func (m *Module) publishApproval(ctx context.Context, start connectionSnapshot, approval agentApproval) bool {
	if !m.acceptsBinding(start.Binding) {
		return false
	}
	// Approval version and safety hashes are the durable identity fence;
	// SQL adapter UpdatedAt stamping is observational, not a second version.
	current, err := m.service.approvedConfig(ctx, start.Binding.Identity, start.Binding.Hello)
	if err != nil || approvalProof(current) != approvalProof(approval) {
		return false
	}
	return m.devices.publish(start, approvalProof(approval))
}
