package identityadmin

import (
	"context"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"gorm.io/gorm"
)

// ToggleableModules is fixed in code; a client cannot add to it.
var ToggleableModules = []string{"tunnel"}

type moduleRow struct {
	ManagementOnly bool
	DomainSuffix   string
	DomainCheck    string
	CheckedAt      *time.Time
	CheckedOrigin  string
	Module         string    `gorm:"primaryKey"`
	Enabled        bool      `gorm:"not null"`
	Version        int64     `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
}

func (moduleRow) TableName() string { return "starter_platform_modules" }

// ModuleState is the online state of one toggleable module. Version 0 means the
// module has never been configured. The same version protects both operations.
type ModuleState struct {
	ManagementOnly bool       `json:"managementOnly"`
	LocalConsole   bool       `json:"localConsole"`
	NoAgentBuild   bool       `json:"noAgentBuild"`
	DomainSuffix   string     `json:"suffix"`
	DomainCheck    string     `json:"check"`
	CheckedAt      *time.Time `json:"checkedAt,omitempty"`
	CheckedOrigin  string     `json:"-"`
	Catalog        bool       `json:"catalog"`
	Locked         bool       `json:"suffixLocked"`
	Running        bool       `json:"running"`
	ID             string     `json:"id"`
	Enabled        bool       `json:"enabled"`
	Available      bool       `json:"available"`
	Version        int64      `json:"version"`
	UpdatedAt      *time.Time `json:"updatedAt,omitempty"`
}

type ModuleStateInput struct {
	ManagementOnly bool   `json:"managementOnly"`
	Enabled        bool   `json:"enabled"`
	Version        int64  `json:"version"`
	Reason         string `json:"reason"`
}

func toggleable(id string) bool {
	for _, m := range ToggleableModules {
		if m == id {
			return true
		}
	}
	return false
}

func readModule(db *gorm.DB, id string) (ModuleState, error) {
	var row moduleRow
	state := ModuleState{ID: id}
	if id == "tunnel" {
		if err := db.Raw("SELECT EXISTS(SELECT 1 FROM starter_tunnel_entries WHERE enabled=TRUE)").Scan(&state.Catalog).Error; err != nil {
			return state, err
		}
		if err := db.Raw("SELECT EXISTS(SELECT 1 FROM starter_tunnel_applications WHERE deleted=FALSE)").Scan(&state.Locked).Error; err != nil {
			return state, err
		}
	}
	err := db.Where("module = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	state.ManagementOnly = row.ManagementOnly
	state.DomainSuffix, state.DomainCheck, state.CheckedAt, state.CheckedOrigin = row.DomainSuffix, row.DomainCheck, row.CheckedAt, row.CheckedOrigin
	at := row.UpdatedAt.UTC()
	state.Enabled, state.Version, state.UpdatedAt = row.Enabled, row.Version, &at
	return state, nil
}

// ModuleEnabled reads the persisted state without an actor. Startup uses it to
// restore the last decision; it grants nothing to any caller.
func ModuleEnabled(ctx context.Context, db *gorm.DB, id string) (bool, error) {
	if !toggleable(id) {
		return false, access.ErrInvalid
	}
	state, err := readModule(identitystore.Quiet(db).WithContext(ctx), id)
	return state.Enabled, err
}

// Modules lists toggleable modules for a platform reader.
func (s *Service) Modules(ctx context.Context, available func(string) bool) ([]ModuleState, error) {
	if _, err := s.require(ctx, s.db.WithContext(ctx), "", "platform.modules.read"); err != nil {
		return nil, err
	}
	out := make([]ModuleState, 0, len(ToggleableModules))
	for _, id := range ToggleableModules {
		state, err := readModule(s.db.WithContext(ctx), id)
		if err != nil {
			return nil, err
		}
		state.Available = available(id)
		out = append(out, state)
	}
	return out, nil
}

// SetModuleEnabled records the decision and its audit event in one transaction.
func (s *Service) SetModuleEnabled(ctx context.Context, id string, in ModuleStateInput) (ModuleState, error) {
	return setModule(ctx, s.db, s, id, in)
}

// OperatorSetModule is an offline decision. It cannot assert a passing probe.
func OperatorSetModule(ctx context.Context, db *gorm.DB, id string, enabled bool, reason string) (ModuleState, error) {
	return setModule(ctx, db, nil, id, ModuleStateInput{Enabled: enabled, Reason: reason})
}

func setModule(ctx context.Context, db *gorm.DB, actor *Service, id string, in ModuleStateInput) (ModuleState, error) {
	var out ModuleState
	if !toggleable(id) || in.Version < 0 || !reasonOK(in.Reason) || (!in.Enabled && in.ManagementOnly) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error {
		source := "operator"
		if actor != nil {
			source = "platform"
			if err := actor.Require(ctx, tx, "", "platform.modules.read", "platform.modules.manage"); err != nil {
				return err
			}
		}
		before, err := readModule(tx, id)
		if err != nil {
			return err
		}
		if actor != nil && before.Version != in.Version {
			return access.ErrConflict
		}
		if before.Enabled == in.Enabled {
			if actor != nil {
				return access.Because("module_state_unchanged", access.ErrConflict)
			}
			out = before
			return nil
		}
		if in.Enabled {
			if !before.Catalog && before.DomainSuffix == "" {
				return access.Because("domain_required", access.ErrConflict)
			}
			if in.ManagementOnly && before.DomainSuffix == "" || !in.ManagementOnly && before.DomainSuffix != "" && (before.DomainCheck != tunneldomain.Passed || before.CheckedAt == nil || before.CheckedOrigin == "") {
				return access.Because("domain_not_ready", access.ErrConflict)
			}
		}
		out = before
		out.Enabled, out.ManagementOnly = in.Enabled, in.ManagementOnly
		if err = saveModule(tx, &out); err != nil {
			return err
		}
		action := "module.disable"
		if in.Enabled {
			action = "module.enable"
		}
		return Audit(ctx, tx, "", action, id, source, in.Reason, map[string]any{"enabled": before.Enabled, "managementOnly": before.ManagementOnly}, map[string]any{"enabled": in.Enabled, "managementOnly": in.ManagementOnly, "suffix": before.DomainSuffix})
	})
	return out, err
}

func saveModule(tx *gorm.DB, state *ModuleState) error {
	now := identitystore.Now()
	row := moduleRow{ManagementOnly: state.ManagementOnly, Module: state.ID, Enabled: state.Enabled, Version: state.Version + 1, UpdatedAt: now, DomainSuffix: state.DomainSuffix, DomainCheck: state.DomainCheck, CheckedAt: state.CheckedAt, CheckedOrigin: state.CheckedOrigin}
	if state.Version == 0 {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	} else {
		res := tx.Model(&moduleRow{}).Where("module = ? AND version = ?", state.ID, state.Version).Select("*").Omit("module").Updates(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return access.ErrConflict
		}
	}
	state.Version = row.Version
	state.UpdatedAt = &now
	state.Available = true
	return nil
}
