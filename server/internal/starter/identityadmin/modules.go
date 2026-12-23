package identityadmin

import (
	"context"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

// ToggleableModules lists the optional modules a deployment may prepare for
// online enable/disable. The list is fixed in code; a client cannot add to it.
var ToggleableModules = []string{"tunnel"}

type moduleRow struct {
	Module    string    `gorm:"primaryKey"`
	Enabled   bool      `gorm:"not null"`
	Version   int64     `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (moduleRow) TableName() string { return "starter_platform_modules" }

// ModuleState is the online state of one toggleable module. Version 0 means the
// module has never been switched; it is then disabled. Available reports whether
// this deployment prepared the module for online toggling.
type ModuleState struct {
	ID        string     `json:"id"`
	Enabled   bool       `json:"enabled"`
	Available bool       `json:"available"`
	Version   int64      `json:"version"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

type ModuleStateInput struct {
	Enabled bool   `json:"enabled"`
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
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
	err := db.Where("module = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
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

// SetModuleEnabled records one enable/disable decision with its reason in the
// same transaction as the platform audit event. The caller applies the runtime
// effect: it prepares resources before calling and releases them afterwards.
func (s *Service) SetModuleEnabled(ctx context.Context, id string, in ModuleStateInput) (ModuleState, error) {
	var out ModuleState
	if !toggleable(id) || in.Version < 0 || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if _, err := s.require(ctx, tx, "", "platform.modules.read", "platform.modules.manage"); err != nil {
			return err
		}
		before, err := readModule(tx, id)
		if err != nil {
			return err
		}
		if before.Version != in.Version {
			return access.ErrConflict
		}
		if before.Enabled == in.Enabled {
			return access.Because("module_state_unchanged", access.ErrConflict)
		}
		now := identitystore.Now()
		row := moduleRow{Module: id, Enabled: in.Enabled, Version: in.Version + 1, UpdatedAt: now}
		if in.Version == 0 {
			err = tx.Create(&row).Error
		} else {
			res := tx.Model(&moduleRow{}).Where("module = ? AND version = ?", id, in.Version).Updates(map[string]any{"enabled": in.Enabled, "version": row.Version, "updated_at": now})
			err = res.Error
			if err == nil && res.RowsAffected != 1 {
				err = access.ErrConflict
			}
		}
		if err != nil {
			return err
		}
		action := "module.disable"
		if in.Enabled {
			action = "module.enable"
		}
		if err = Audit(ctx, tx, "", action, id, "platform", in.Reason, map[string]any{"enabled": before.Enabled}, map[string]any{"enabled": in.Enabled}); err != nil {
			return err
		}
		at := now.UTC()
		out = ModuleState{ID: id, Enabled: in.Enabled, Available: true, Version: row.Version, UpdatedAt: &at}
		return nil
	})
	return out, err
}

// OperatorSetModule is the offline operator path (starterctl). It records the
// decision and an operator audit event without a platform principal. Running
// starterd processes read the state on their next start.
func OperatorSetModule(ctx context.Context, db *gorm.DB, id string, enabled bool, reason string) (ModuleState, error) {
	var out ModuleState
	if !toggleable(id) || !reasonOK(reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error {
		before, err := readModule(tx, id)
		if err != nil {
			return err
		}
		out = before
		if before.Enabled == enabled {
			return nil // already in the requested state: nothing to record
		}
		now := identitystore.Now()
		if before.Version == 0 {
			err = tx.Create(&moduleRow{Module: id, Enabled: enabled, Version: 1, UpdatedAt: now}).Error
		} else {
			err = tx.Model(&moduleRow{}).Where("module = ? AND version = ?", id, before.Version).Updates(map[string]any{"enabled": enabled, "version": before.Version + 1, "updated_at": now}).Error
		}
		if err != nil {
			return err
		}
		action := "module.disable"
		if enabled {
			action = "module.enable"
		}
		if err = Audit(ctx, tx, "", action, id, "operator", reason, map[string]any{"enabled": before.Enabled}, map[string]any{"enabled": enabled}); err != nil {
			return err
		}
		at := now.UTC()
		out = ModuleState{ID: id, Enabled: enabled, Version: before.Version + 1, UpdatedAt: &at}
		return nil
	})
	return out, err
}
