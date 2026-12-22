package main

import (
	"context"

	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"gorm.io/gorm"
)

type deploymentSessionResetReport struct {
	identitystore.ResetReport
	Gateway tunnel.GatewayResetReport `json:"gateway"`
}

func resetDeploymentSessions(ctx context.Context, db *gorm.DB, ack bool) (deploymentSessionResetReport, error) {
	var result deploymentSessionResetReport
	e := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		report, e := identitystore.ResetSessions(ctx, tx, ack)
		if e != nil {
			return e
		}
		gateway, e := tunnel.ResetGatewaySessions(ctx, tx, ack)
		if e != nil {
			return e
		}
		result = deploymentSessionResetReport{ResetReport: report, Gateway: gateway}
		return nil
	})
	if e != nil {
		return deploymentSessionResetReport{}, e
	}
	return result, nil
}
