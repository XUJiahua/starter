package main

import (
	"context"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"gorm.io/gorm"
)

type restoreTrustReport struct {
	Format   string                       `json:"format"`
	Identity deploymentSessionResetReport `json:"identity"`
	Devices  tunnel.MachineResetReport    `json:"devices"`
}

func resetRestoredTrust(ctx context.Context, db *gorm.DB, ack bool) (restoreTrustReport, error) {
	var result restoreTrustReport
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		identity, e := resetDeploymentSessions(ctx, tx, ack)
		if e != nil {
			return e
		}
		devices, e := tunnel.ResetMachineCredentials(ctx, tx, ack)
		if e != nil {
			return e
		}
		result = restoreTrustReport{Format: "starter-tunnel-restore-reset/v1", Identity: identity, Devices: devices}
		return nil
	})
	if err != nil {
		return restoreTrustReport{}, err
	}
	return result, nil
}
