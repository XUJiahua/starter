package identityadmin

import (
	"context"
	"errors"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"gorm.io/gorm"
)

func TestDomainGovernanceAuditModeAndRestore(t *testing.T) {
	f := setup(t)
	const console = "http://127.0.0.1:18892"
	admin := ctx(f.platform)
	in := TunnelDomainInput{Suffix: " Apps.EXAMPLE.net ", Reason: "preview ingress"}
	checker := new(tunneldomain.Checker)
	for _, bad := range []context.Context{context.Background(), ctx(f.owner)} {
		if _, e := f.s.CheckTunnelDomain(bad, in, console, checker); e == nil {
			t.Fatal("unauthorized domain update")
		}
	}
	if _, e := f.s.SetModuleEnabled(admin, "tunnel", ModuleStateInput{Enabled: true, Reason: "start"}); access.ReasonCode(e) != "domain_required" {
		t.Fatalf("no suffix: %v", e)
	}
	state, e := f.s.CheckTunnelDomain(admin, in, console, checker)
	must(t, e)
	if state.Enabled || state.Version != 1 || state.DomainSuffix != "apps.example.net" || state.DomainCheck != "local" || state.CheckedAt == nil || state.CheckedOrigin != console {
		t.Fatalf("local probe: %+v", state)
	}
	if _, e = f.s.CheckTunnelDomain(admin, in, console, checker); !errors.Is(e, access.ErrConflict) {
		t.Fatal("accepted stale version", e)
	}
	if _, e = OperatorSetModule(t.Context(), f.db, "tunnel", true, "force"); access.ReasonCode(e) != "domain_not_ready" {
		t.Error("CLI bypass", e)
	}
	enable := ModuleStateInput{Enabled: true, Version: 1, Reason: "demo"}
	if _, e = f.s.SetModuleEnabled(admin, "tunnel", enable); access.ReasonCode(e) != "domain_not_ready" {
		t.Error("public bypass", e)
	}
	enable.ManagementOnly = true
	state, e = f.s.SetModuleEnabled(admin, "tunnel", enable)
	must(t, e)
	if !state.Enabled || !state.ManagementOnly || state.Version != 2 {
		t.Error("wrong state", state)
	}
	in.Version = 2
	if _, e = f.s.CheckTunnelDomain(admin, in, console, checker); access.ReasonCode(e) != "domain_stop_first" {
		t.Error("probe while enabled", e)
	}
	if _, e = OperatorTunnelDomain(t.Context(), f.db, "other.example.net", console); access.ReasonCode(e) != "domain_stop_first" {
		t.Error("CLI while enabled", e)
	}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return ResetTunnelProof(t.Context(), tx) }))
	state, e = TunnelState(t.Context(), f.db)
	must(t, e)
	if state.Enabled || state.CheckedAt != nil || state.DomainCheck != "" || state.CheckedOrigin != "" || state.DomainSuffix != "apps.example.net" || state.Version != 3 {
		t.Fatalf("restore trusted old ingress: %+v", state)
	}
	for i := 0; i < 2; i++ {
		state, e = OperatorTunnelDomain(t.Context(), f.db, "draft.example.net", console)
		must(t, e)
		if state.Version != 4 || state.CheckedAt != nil || state.DomainCheck != "" {
			t.Fatalf("CLI draft: %+v", state)
		}
	}
	rows, e := f.s.AuditEvents(admin, "", AuditFilter{Action: "module.domain"}, 25, 0)
	must(t, e)
	if len(rows) != 3 {
		t.Fatalf("domain audit count %d", len(rows))
	}
	must(t, f.db.Migrator().DropTable(&auditEvent{}))
	in.Version = 4
	if _, e = f.s.CheckTunnelDomain(admin, in, console, checker); e == nil {
		t.Fatal("saved without audit")
	}
	state, e = TunnelState(t.Context(), f.db)
	must(t, e)
	if state.Version != 4 || state.DomainSuffix != "draft.example.net" {
		t.Fatal("audit failure did not roll back")
	}
}

func TestDomainProofCannotCommitAfterConcurrentChange(t *testing.T) {
	f := setup(t)
	const origin = "https://control.example.com"
	in := TunnelDomainInput{Suffix: "apps.example.net", Reason: "probe completed"}
	_, e := OperatorTunnelDomain(t.Context(), f.db, "other.example.net", origin)
	must(t, e)
	if _, e = saveDomain(ctx(f.platform), f.db, f.s, in, origin, tunneldomain.Passed); !errors.Is(e, access.ErrConflict) {
		t.Fatalf("stale proof: %v", e)
	}
	in.Version = 1
	if _, e = saveDomain(ctx(f.owner), f.db, f.s, in, origin, tunneldomain.Passed); !errors.Is(e, access.ErrForbidden) {
		t.Fatalf("lost authority: %v", e)
	}
	state, e := TunnelState(t.Context(), f.db)
	must(t, e)
	if state.DomainSuffix != "other.example.net" || state.DomainCheck != "" || state.Version != 1 {
		t.Fatal("unauthorized probe committed")
	}
	state, e = saveDomain(ctx(f.platform), f.db, f.s, in, origin, tunneldomain.Passed)
	must(t, e)
	if state.ManagementOnly || state.CheckedOrigin != origin {
		t.Fatal("successful probe not bound to origin")
	}
	state, e = f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: true, ManagementOnly: true, Version: 2, Reason: "management chosen"})
	must(t, e)
	if !state.ManagementOnly || state.DomainCheck != tunneldomain.Passed {
		t.Fatal("verification changed activation choice")
	}
	_, e = f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: false, Version: 3, Reason: "stop"})
	must(t, e)
	_, e = f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: true, Version: 4, Reason: "verified"})
	must(t, e)
}
