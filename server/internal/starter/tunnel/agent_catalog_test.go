//go:build linux && (amd64 || arm64)

package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"gorm.io/gorm"
)

func catalogReference(t *testing.T, b *agentartifact.Bundle) agentartifact.Reference {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(dir, "starteredge"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(file, b.Open())
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatal("owned fixture copy failed")
	}
	raw, _ := json.Marshal(b.Descriptor())
	if err = os.WriteFile(filepath.Join(dir, "starteredge-artifact.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return agentartifact.Reference{Directory: dir, Info: b.Descriptor().Info, SHA256: b.Descriptor().SHA256}
}
func TestAgentCatalogStoppedGovernanceStaleAuditRollbackAndWithdrawal(t *testing.T) {
	current := catalogReference(t, ownedDownloadBundle(t))
	oldInfo := current.Info
	oldInfo.BuildID = "22222222-2222-4222-8222-222222222222"
	oldInfo.SourceHash = strings.Repeat("c", 64)
	previous := catalogReference(t, ownedDownloadBundleInfo(t, oldInfo))
	single, err := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current})
	if err != nil {
		t.Fatal(err)
	}
	dual, err := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current, Previous: &previous})
	if err != nil {
		t.Fatal(err)
	}

	originalDigest := dual.Digest()
	projected := dual.Descriptors()
	projected[0].Info = oldInfo
	raw := dual.Manifest()
	raw[0] = '!'
	if dual.Digest() != originalDigest || dual.Descriptors()[0].Info != current.Info || string(dual.Manifest()) == string(raw) {
		t.Fatal("mutable descriptor/manifest alias escaped")
	}
	for _, bad := range []agentartifact.CatalogInput{
		{Format: "unknown", Current: current},
		{Format: "starter-edge-catalog-input/v1", Current: agentartifact.Reference{Directory: current.Directory, Info: current.Info, SHA256: strings.Repeat("0", 64)}},
		{Format: "starter-edge-catalog-input/v1", Current: agentartifact.Reference{Directory: current.Directory, Info: oldInfo, SHA256: current.SHA256}},
		{Format: "starter-edge-catalog-input/v1", Current: current, Previous: &current},
	} {
		if _, e := agentartifact.LoadCatalog(bad); e == nil {
			t.Fatal("unknown/forged/duplicate build accepted")
		}
	}
	link := filepath.Join(t.TempDir(), "linked")
	if e := os.Symlink(previous.Directory, link); e != nil {
		t.Fatal(e)
	}
	wrongDirectory := previous
	wrongDirectory.Directory = link
	if _, e := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current, Previous: &wrongDirectory}); e == nil {
		t.Fatal("symlink directory accepted")
	}
	executable := filepath.Join(previous.Directory, "starteredge")
	file, e := os.OpenFile(executable, os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = file.WriteAt([]byte("!"), 0); e != nil {
		t.Fatal(e)
	}
	file.Close()
	if _, e = agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current, Previous: &previous}); e == nil {
		t.Fatal("tampered second bundle accepted")
	}
	if dual.Digest() != originalDigest {
		t.Fatal("loaded immutable catalogue changed after source inode mutation")
	}
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	if err = f.db.Model(&Agent{}).Where("id=?", agent.ID).Update("credential_hash", strings.Repeat("d", 64)).Error; err != nil {
		t.Fatal(err)
	}
	h := testConnectionHello()
	approval := agentApproval{AgentID: agent.ID, TenantID: "alpha", OwnerID: agent.OwnerID, SiteID: site.ID, Generation: agent.Generation, SiteRevision: site.SafetyRevision, ConfigHash: h.ConfigHash, TargetsHash: strings.Repeat("e", 64), BuildID: h.BuildID, SourceHash: h.SourceHash, SourceRevision: h.Revision, Capability: h.Capability, Approved: true, ApprovedBy: agent.OwnerID, AuthorityVersion: strings.Repeat("f", 64), Version: 1}
	if err = f.db.Create(&approval).Error; err != nil {
		t.Fatal(err)
	}
	id := AgentIdentity{TenantID: "alpha", SiteID: site.ID, AgentID: agent.ID, Generation: agent.Generation}
	if _, err = f.s.approvedConfig(context.Background(), id, h); err != nil {
		t.Fatal("default exact-current approval rejected", err)
	}
	if err = requireDefaultAgentCatalog(context.Background(), f.db); err != nil {
		t.Fatal(err)
	}
	fake := h
	fake.Info = oldInfo
	headers := http.Header{}
	encoded, headerErr := fake.HeaderValue()
	if headerErr != nil {
		t.Fatal(headerErr)
	}
	headers.Set("X-Starter-Edge-Metadata", encoded)
	if _, err := agentmeta.ReadHello(headers, h.Info); err == nil {
		t.Fatal("default parser accepted unapproved old Build")
	}
	if fake.Compatible(h.Info) {
		t.Fatal("global Hello compatibility widened")
	}

	actor, _ := identity.FromContext(f.alice)
	opts := ModuleOptions{Build: current.Info, ConsoleURL: "https://console.example", CatalogHosts: []string{"edge.example"}, Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil }, Verify: func(context.Context, SessionReference) (identity.Principal, error) { return actor, nil }}
	m, e := NewModule(context.Background(), f.db, opts)
	if e != nil {
		t.Fatal("default exact-current Module rejected", e)
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	e = m.Close(closeCtx)
	cancel()
	if e != nil {
		t.Fatal(e)
	}
	plan, err := PlanAgentCatalog(context.Background(), f.db, dual)
	if err != nil || plan.Revision != 0 || plan.Bundles != 2 {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), f.db, dual, plan.SHA256, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("missing stop ack accepted")
	}
	if _, err = ApplyAgentCatalog(context.Background(), f.db, dual, strings.Repeat("0", 64), true); !errors.Is(err, ErrConflict) {
		t.Fatal("unreviewed plan accepted")
	}
	const hook = "catalog-audit-rollback"
	if err = f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_audit_events" {
			tx.AddError(errors.New("synthetic audit rejection"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), f.db, dual, plan.SHA256, true); err == nil {
		t.Fatal("audit failure committed catalogue")
	}
	f.db.Callback().Create().Remove(hook)
	state, err := readAgentCatalog(f.db, false)
	if err != nil || state.Revision != 0 {
		t.Fatal("failed audit advanced revision")
	}
	if _, err = f.s.approvedConfig(context.Background(), id, h); err != nil {
		t.Fatal("audit rollback lost old approval", err)
	}
	applied, err := ApplyAgentCatalog(context.Background(), f.db, dual, plan.SHA256, true)
	if err != nil || applied.AppliedRevision != 1 {
		t.Fatal(err)
	}
	if _, err = f.s.approvedConfig(context.Background(), id, h); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("old approved proof survived catalogue change", err)
	}
	if err = requireDefaultAgentCatalog(context.Background(), f.db); !errors.Is(err, ErrCatalogRuntimeUnavailable) {
		t.Fatal("half-wired multi-build runtime activated")
	}

	management := opts
	management.ManagementOnly = true
	for _, catalog := range []*agentartifact.Catalog{nil, single, dual} {
		management.AgentCatalog = catalog
		_, err := loadRuntimeAgentCatalog(t.Context(), f.db, management)
		if catalog == dual && err != nil || catalog != dual && !errors.Is(err, ErrCatalogRuntimeUnavailable) {
			t.Fatal("management mode lost the approved catalogue boundary", err)
		}
	}
	if unexpected, e := NewModule(context.Background(), f.db, opts); !errors.Is(e, ErrCatalogRuntimeUnavailable) {
		if unexpected != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			unexpected.Close(ctx)
			cancel()
		}
		t.Fatal("configured runtime did not fail closed", e)
	}
	if _, err = ApplyAgentCatalog(context.Background(), f.db, dual, plan.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale plan replayed")
	}
	for n, c := range []*agentartifact.Catalog{single, dual} {
		next, err := PlanAgentCatalog(context.Background(), f.db, c)
		if err != nil {
			t.Fatal(err)
		}
		applied, err := ApplyAgentCatalog(context.Background(), f.db, c, next.SHA256, true)
		if err != nil || applied.AppliedRevision != int64(n+2) {
			t.Fatal("catalogue revision reused", err)
		}
		if _, err = f.s.approvedConfig(context.Background(), id, h); !errors.Is(err, ErrAdmissionChanged) {
			t.Fatal("withdraw/re-add revived proof", err)
		}
	}
	var after agentApproval
	if err = f.db.Where("agent_id=?", agent.ID).Take(&after).Error; err != nil || after.Approved || after.Version != 4 || after.CatalogRevision != 0 {
		t.Fatal("withdrawal did not retain version fence", err)
	}
	var audits int64
	if err = f.db.Table("starter_audit_events").Where("action='tunnel.agents.catalog.apply'").Count(&audits).Error; err != nil || audits != 3 {
		t.Fatal("audit cardinality drift", audits, err)
	}
	// Both monotonic version domains must refuse exhaustion atomically.
	next, err := PlanAgentCatalog(context.Background(), f.db, single)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.Model(&agentApproval{}).Where("agent_id=?", agent.ID).Update("version", int64(math.MaxInt64)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), f.db, single, next.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("approval overflow accepted", err)
	}
	state, err = readAgentCatalog(f.db, false)
	if err != nil || state.Revision != 3 {
		t.Fatal("overflow partially committed catalogue", err)
	}
	if err = f.db.Where("agent_id=?", agent.ID).Take(&after).Error; err != nil || after.Version != math.MaxInt64 {
		t.Fatal("overflow changed approval", err)
	}
	if err = f.db.Model(&agentApproval{}).Where("agent_id=?", agent.ID).Update("version", 4).Error; err != nil {
		t.Fatal(err)
	}
	if err = f.db.Model(&agentCatalogState{}).Where("id=1").Update("revision", int64(math.MaxInt64)).Error; err != nil {
		t.Fatal(err)
	}
	next, err = PlanAgentCatalog(context.Background(), f.db, single)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), f.db, single, next.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("catalogue overflow accepted", err)
	}
	if err = f.db.Table("starter_audit_events").Where("action='tunnel.agents.catalog.apply'").Count(&audits).Error; err != nil || audits != 3 {
		t.Fatal("overflow wrote audit", err)
	}
	if _, err = PlanAgentCatalog(context.Background(), f.db, &agentartifact.Catalog{}); !errors.Is(err, ErrInvalid) {
		t.Fatal("metadata-only fake catalogue accepted")
	}
	if err = identitystore.Locked(context.Background(), f.db, func(tx *gorm.DB) error {
		return tx.Model(&agentCatalogState{}).Where("id=1").Update("manifest", `{"unknown":true}`).Error
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = PlanAgentCatalog(context.Background(), f.db, single); !errors.Is(err, ErrSchema) {
		t.Fatal("tampered persisted manifest accepted")
	}
}
