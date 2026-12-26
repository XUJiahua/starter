package identityadmin

import (
	"context"
	"errors"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/access"
)

func TestModuleStateRequiresPlatformKeysVersionAndAudits(t *testing.T) {
	f := setup(t)
	must(t, f.db.Exec("INSERT INTO starter_tunnel_entries(id, public_host, public_hostname, base_profile, enabled, version) VALUES ('19cd44e7-871c-428e-a320-e141281f75ce','edge.example','edge.example','website-independent',TRUE,1)").Error)
	available := func(id string) bool { return id == "tunnel" }

	states, err := f.s.Modules(ctx(f.platform), available)
	must(t, err)
	if len(states) != 1 || states[0].ID != "tunnel" || states[0].Enabled || states[0].Version != 0 || !states[0].Available {
		t.Fatalf("initial module state: %+v", states)
	}
	if _, err = f.s.Modules(ctx(f.owner), available); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("tenant owner read platform modules: %v", err)
	}
	if _, err = f.s.SetModuleEnabled(ctx(f.owner), "tunnel", ModuleStateInput{Enabled: true, Reason: "owner"}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("tenant owner toggled module: %v", err)
	}
	for _, bad := range []struct {
		id string
		in ModuleStateInput
	}{{"projects", ModuleStateInput{Enabled: true, Reason: "x"}}, {"tunnel", ModuleStateInput{Enabled: true}}, {"tunnel", ModuleStateInput{Enabled: true, Version: -1, Reason: "x"}}} {
		if _, err = f.s.SetModuleEnabled(ctx(f.platform), bad.id, bad.in); !errors.Is(err, access.ErrInvalid) {
			t.Fatalf("invalid module input accepted: %+v %v", bad, err)
		}
	}

	on, err := f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: true, Version: 0, Reason: "open edge"})
	must(t, err)
	if !on.Enabled || on.Version != 1 || on.UpdatedAt == nil {
		t.Fatalf("enable result: %+v", on)
	}
	if enabled, err := ModuleEnabled(context.Background(), f.db, "tunnel"); err != nil || !enabled {
		t.Fatalf("persisted state: %v %v", enabled, err)
	}
	if _, err = f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: false, Version: 0, Reason: "stale"}); !errors.Is(err, access.ErrConflict) || access.ReasonCode(err) != "" {
		t.Fatalf("stale version accepted: %v", err)
	}
	if _, err = f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: true, Version: 1, Reason: "again"}); access.ReasonCode(err) != "module_state_unchanged" {
		t.Fatalf("unchanged state accepted: %v", err)
	}
	off, err := f.s.SetModuleEnabled(ctx(f.platform), "tunnel", ModuleStateInput{Enabled: false, Version: 1, Reason: "close edge"})
	must(t, err)
	if off.Enabled || off.Version != 2 {
		t.Fatalf("disable result: %+v", off)
	}
	for action, reason := range map[string]string{"module.enable": "open edge", "module.disable": "close edge"} {
		rows, err := f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Action: action}, 25, 0)
		must(t, err)
		if len(rows) != 1 || rows[0].Reason != reason {
			t.Fatalf("audit %s: %+v", action, rows)
		}
	}
}

func TestOperatorModuleDecisionIsAuditedAndIdempotent(t *testing.T) {
	f := setup(t)
	must(t, f.db.Exec("INSERT INTO starter_tunnel_entries(id, public_host, public_hostname, base_profile, enabled, version) VALUES ('19cd44e7-871c-428e-a320-e141281f75ce','edge.example','edge.example','website-independent',TRUE,1)").Error)
	if _, err := OperatorSetModule(context.Background(), f.db, "projects", true, "x"); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unknown module accepted")
	}
	if _, err := OperatorSetModule(context.Background(), f.db, "tunnel", true, ""); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("missing reason accepted")
	}
	for i := 0; i < 2; i++ {
		state, err := OperatorSetModule(context.Background(), f.db, "tunnel", true, "deploy demo")
		must(t, err)
		if !state.Enabled || state.Version != 1 {
			t.Fatalf("operator enable: %+v", state)
		}
	}
	rows, err := f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Action: "module.enable"}, 25, 0)
	must(t, err)
	if len(rows) != 1 || rows[0].Reason != "deploy demo" {
		t.Fatalf("operator audit: %+v", rows)
	}
}
