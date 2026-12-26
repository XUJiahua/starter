package identityadmin

import (
	"context"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"gorm.io/gorm"
)

type TunnelDomainInput struct {
	Suffix  string `json:"suffix"`
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

// TunnelState is a startup/assembly read. Never expose it in place of Modules.
func TunnelState(ctx context.Context, db *gorm.DB) (ModuleState, error) {
	return readModule(identitystore.Quiet(db).WithContext(ctx), "tunnel")
}

func canChangeDomain(state ModuleState, suffix string) error {
	if state.Enabled {
		return access.Because("domain_stop_first", access.ErrConflict)
	}
	if state.Catalog || (state.Locked && state.DomainSuffix != suffix) {
		return access.Because("domain_in_use", access.ErrConflict)
	}
	return nil
}

// CheckTunnelDomain performs network work only after authorization, without a
// database lock. Commit repeats authorization and the complete version check.
func (s *Service) CheckTunnelDomain(ctx context.Context, in TunnelDomainInput, console string, checker *tunneldomain.Checker) (ModuleState, error) {
	var out ModuleState
	if err := s.Require(ctx, s.db.WithContext(ctx), "", "platform.modules.read", "platform.modules.manage"); err != nil {
		return out, err
	}
	if console == "" || checker == nil || !reasonOK(in.Reason) || in.Version < 0 {
		return out, access.ErrInvalid
	}
	in.Suffix = strings.ToLower(strings.TrimSpace(in.Suffix))
	if err := tunneldomain.Validate(in.Suffix, console); err != nil {
		return out, err
	}
	state, err := TunnelState(ctx, s.db)
	if err != nil {
		return out, err
	}
	if state.Version != in.Version {
		return out, access.ErrConflict
	}
	if err = canChangeDomain(state, in.Suffix); err != nil {
		return out, err
	}
	result := "local"
	if strings.HasPrefix(console, "https://") {
		result, err = checker.Check(ctx, in.Suffix)
		if err != nil {
			return out, err
		}
	}
	return saveDomain(ctx, s.db, s, in, console, result)
}

// OperatorTunnelDomain saves only an unverified draft; no CLI flag can
// supply a probe result or authorize an unverified public origin.
func OperatorTunnelDomain(ctx context.Context, db *gorm.DB, suffix, console string) (ModuleState, error) {
	suffix = strings.ToLower(strings.TrimSpace(suffix))
	if err := tunneldomain.Validate(suffix, console); err != nil {
		return ModuleState{}, err
	}
	return saveDomain(ctx, db, nil, TunnelDomainInput{Suffix: suffix, Reason: "starterctl tunnel-domain"}, "", "")
}

func saveDomain(ctx context.Context, db *gorm.DB, actor *Service, in TunnelDomainInput, console, result string) (ModuleState, error) {
	var out ModuleState
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error {
		source := "operator"
		if actor != nil {
			source = "platform"
			if err := actor.Require(ctx, tx, "", "platform.modules.read", "platform.modules.manage"); err != nil {
				return err
			}
		}
		before, err := readModule(tx, "tunnel")
		if err != nil {
			return err
		}
		if actor != nil && before.Version != in.Version {
			return access.ErrConflict
		}
		if err = canChangeDomain(before, in.Suffix); err != nil {
			return err
		}
		out = before
		if actor == nil && before.DomainSuffix == in.Suffix {
			return nil
		}
		out.DomainSuffix, out.DomainCheck, out.CheckedOrigin, out.CheckedAt = in.Suffix, result, console, nil
		if actor != nil {
			at := identitystore.Now()
			out.CheckedAt = &at
		}
		if err = saveModule(tx, &out); err != nil {
			return err
		}
		describe := func(state ModuleState) map[string]any {
			return map[string]any{"suffix": state.DomainSuffix, "check": state.DomainCheck, "version": state.Version}
		}
		return Audit(ctx, tx, "", "module.domain", "tunnel", source, in.Reason, describe(before), describe(out))
	})
	return out, err
}

// ResetTunnelProof is part of the offline restore transaction. A restored
// proof cannot authorize the ingress of another deployment.
func ResetTunnelProof(ctx context.Context, tx *gorm.DB) error {
	state, err := readModule(tx, "tunnel")
	if err != nil || state.DomainSuffix == "" || (!state.Enabled && state.CheckedAt == nil && state.DomainCheck == "" && state.CheckedOrigin == "") {
		return err
	}
	before := map[string]any{"enabled": state.Enabled, "check": state.DomainCheck, "version": state.Version}
	state.ManagementOnly = false
	state.Enabled, state.DomainCheck, state.CheckedOrigin, state.CheckedAt = false, "", "", nil
	if err = saveModule(tx, &state); err != nil {
		return err
	}
	return Audit(ctx, tx, "", "module.domain", "tunnel", "operator", "restore reset", before, map[string]any{"enabled": false, "check": "", "version": state.Version})
}
