// starterctl is an offline operator tool. It is never exposed by the application API.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/attachmentimport"
	"github.com/XUJiahua/starter/server/internal/starter/auditread"
	"github.com/XUJiahua/starter/server/internal/starter/customerimport"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"os"
	"regexp"
	"time"

	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func run() error {
	if len(os.Args) >= 2 && os.Args[1] == "agent-build-stamp" {
		return agentBuildStamp(os.Args[2:], os.Stdout)
	}
	if len(os.Args) >= 2 && os.Args[1] == "advanced-check" {
		return checkAdvanced(os.Args[2:], os.Stdout)
	}
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: starterctl init|tunnel-domain|module-enable|module-disable|audit-read|install|migrate|check|attachment-import-check|attachment-import-apply|customer-import-scan|customer-import-check|customer-import-apply -driver pgsql|sqlite (DSN from STARTER_DATABASE_DSN)")
	}
	flags := flag.NewFlagSet("starterctl", flag.ContinueOnError)
	ackStopped := flags.Bool("ack-stopped", false, "acknowledge all deployment HTTP processes stopped before offline trust reset")
	initUsername := flags.String("username", "", "first platform administrator local username (init only)")
	initName := flags.String("display-name", "", "first platform administrator display name (init only)")
	initEmail := flags.String("email", "", "optional first platform administrator display email (init only)")
	globalAudit := flags.Bool("global-audit", false, "explicit operator selection of all tenant and global audit records")
	afterEvent := flags.String("after-event", "", "exclusive audit event cursor in selected scope")
	driver := flags.String("driver", "pgsql", "pgsql or sqlite")
	tenant := flags.String("tenant", "", "tenant slug for audit selection")
	plan := flags.String("plan", "", "reviewed import plan or tunnel catalogue input")
	sourceRoot := flags.String("source-root", "", "immutable local legacy snapshot root for attachment import")
	afterID := flags.Int64("after-id", 0, "exclusive legacy customer ID cursor for customer-import-scan")
	scanLimit := flags.Int("limit", 100, "customer-import-scan page size 1..100")
	passwordEnv := flags.String("password-env", "", "environment variable with first administrator temporary password (init only)")
	planSHA := flags.String("plan-sha256", "", "exact reviewed plan SHA-256 for offline apply")
	suffix := flags.String("suffix", "", "application DNS suffix (tunnel-domain)")
	moduleID := flags.String("module", "", "toggleable module id (module-enable/module-disable)")
	reason := flags.String("reason", "", "audited reason (module-enable/module-disable)")
	if err := flags.Parse(os.Args[2:]); err != nil {
		return err
	}
	command := os.Args[1]
	switch command {
	case "tunnel-domain", "tunnel-agent-catalog-plan", "tunnel-agent-catalog-apply", "tunnel-health-owner-permission-plan", "tunnel-health-owner-permission-apply", "tunnel-owner-permission-plan", "tunnel-owner-permission-apply", "tunnel-entry-plan", "tunnel-entry-apply", "identity-sessions-reset", "tunnel-restore-reset", "module-enable", "module-disable", "init", "install", "migrate", "check", "audit-read", "attachment-import-check", "attachment-import-apply", "customer-import-scan", "customer-import-check", "customer-import-apply":
	default:
		return fmt.Errorf("unknown or retired command; manage accounts, tenants and roles in the platform UI")
	}

	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}

	if command == "identity-sessions-reset" || command == "tunnel-restore-reset" {
		valid := true
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "driver" && f.Name != "ack-stopped" {
				valid = false
			}
		})
		if !valid || !*ackStopped {
			return fmt.Errorf("offline trust reset accepts only -driver and requires -ack-stopped after stopping deployment processes")
		}
	}

	if command == "tunnel-domain" {
		valid := *suffix != ""
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "suffix" && f.Name != "driver" {
				valid = false
			}
		})
		if !valid {
			return fmt.Errorf("tunnel-domain requires -suffix")
		}
	} else if *suffix != "" {
		return fmt.Errorf("-suffix requires tunnel-domain")
	}
	if command == "module-enable" || command == "module-disable" {
		valid := *moduleID != "" && *reason != ""
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "driver" && f.Name != "module" && f.Name != "reason" {
				valid = false
			}
		})
		if !valid {
			return fmt.Errorf("module-enable/module-disable require -module and -reason")
		}
	}
	if command == "tunnel-agent-catalog-plan" || command == "tunnel-agent-catalog-apply" {
		valid := *plan != "" && (command != "tunnel-agent-catalog-apply" || (*ackStopped && len(*planSHA) == 64))
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "driver" && f.Name != "plan" && !(command == "tunnel-agent-catalog-apply" && (f.Name == "ack-stopped" || f.Name == "plan-sha256")) {
				valid = false
			}
		})
		if !valid {
			return fmt.Errorf("agent catalogue requires -plan; apply requires -ack-stopped and exact -plan-sha256")
		}
	}
	if command == "tunnel-entry-plan" || command == "tunnel-entry-apply" {
		valid := *plan != "" && (command != "tunnel-entry-apply" || (*ackStopped && len(*planSHA) == 64))
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "driver" && f.Name != "plan" && !(command == "tunnel-entry-apply" && (f.Name == "plan-sha256" || f.Name == "ack-stopped")) {
				valid = false
			}
		})
		if !valid {
			return fmt.Errorf("entry catalogue requires -plan; apply also requires -ack-stopped and exact -plan-sha256")
		}
	}
	if command == "tunnel-owner-permission-plan" || command == "tunnel-owner-permission-apply" || command == "tunnel-health-owner-permission-plan" || command == "tunnel-health-owner-permission-apply" {
		valid := *tenant != "" && ((command != "tunnel-owner-permission-apply" && command != "tunnel-health-owner-permission-apply") || (*ackStopped && len(*planSHA) == 64))
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "driver" && f.Name != "tenant" && !((command == "tunnel-owner-permission-apply" || command == "tunnel-health-owner-permission-apply") && (f.Name == "ack-stopped" || f.Name == "plan-sha256")) {
				valid = false
			}
		})
		if !valid {
			return fmt.Errorf("owner permission upgrade requires -tenant; apply also requires -ack-stopped and exact -plan-sha256")
		}
	}
	dsn := os.Getenv("STARTER_DATABASE_DSN")
	if dsn == "" {
		return fmt.Errorf("STARTER_DATABASE_DSN is required")
	}
	var dialect gorm.Dialector
	switch *driver {
	case "pgsql":
		dialect = postgres.Open(dsn)
	case "sqlite":
		dialect = starterdb.SQLite(dsn)
	default:
		return fmt.Errorf("unsupported driver")
	}
	// Do not log a connection string or credentials on connection failures.
	db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fmt.Errorf("database connection failed (check driver and STARTER_DATABASE_DSN)")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	switch command {
	case "tunnel-agent-catalog-plan", "tunnel-agent-catalog-apply":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		result, e := agentCatalogue(ctx, db, *plan, *planSHA, command == "tunnel-agent-catalog-apply", *ackStopped)
		if e != nil {
			return fmt.Errorf("agent catalogue operation rejected")
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "tunnel-health-owner-permission-plan", "tunnel-health-owner-permission-apply", "tunnel-owner-permission-plan", "tunnel-owner-permission-apply":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		var result tunnel.OwnerPermissionPlan
		var e error
		if command == "tunnel-health-owner-permission-plan" {
			result, e = tunnel.PlanHealthOwnerPermissions(ctx, db, *tenant)
		} else if command == "tunnel-health-owner-permission-apply" {
			result, e = tunnel.ApplyHealthOwnerPermissions(ctx, db, *tenant, *planSHA, *ackStopped)
		} else if command == "tunnel-owner-permission-plan" {
			result, e = tunnel.PlanOwnerPermissions(ctx, db, *tenant)
		} else {
			result, e = tunnel.ApplyOwnerPermissions(ctx, db, *tenant, *planSHA, *ackStopped)
		}
		if e != nil {
			return fmt.Errorf("owner permission upgrade rejected")
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "tunnel-entry-plan", "tunnel-entry-apply":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		result, e := entryCatalogue(ctx, db, *plan, *planSHA, command == "tunnel-entry-apply", *ackStopped)
		if e != nil {
			return fmt.Errorf("entry catalogue operation rejected: %w", e)
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "tunnel-restore-reset":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		report, e := resetRestoredTrust(ctx, db, *ackStopped)
		if e != nil {
			return fmt.Errorf("restored tunnel trust reset failed")
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	case "identity-sessions-reset":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		report, e := resetDeploymentSessions(ctx, db, *ackStopped)
		if e != nil {
			return fmt.Errorf("identity session reset failed")
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	case "tunnel-domain":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		state, e := identityadmin.OperatorTunnelDomain(ctx, db, *suffix, os.Getenv("STARTER_PUBLIC_URL"))
		if e != nil {
			return fmt.Errorf("invalid or locked tunnel domain")
		}
		return json.NewEncoder(os.Stdout).Encode(state)
	case "module-enable", "module-disable":
		if e := migrate.Check(ctx, db); e != nil {
			return e
		}
		state, e := identityadmin.OperatorSetModule(ctx, db, *moduleID, command == "module-enable", *reason)
		if e != nil {
			return fmt.Errorf("module state change failed")
		}
		return json.NewEncoder(os.Stdout).Encode(state)
	case "init":
		if err := migrate.Check(ctx, db); err != nil {
			return err
		}
		if !regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,99}$`).MatchString(*passwordEnv) {
			return fmt.Errorf("init requires -password-env naming an environment variable")
		}
		secret, ok := os.LookupEnv(*passwordEnv)
		if !ok {
			return fmt.Errorf("init password environment variable is missing")
		}
		account, err := identityadmin.New(db, modules.Catalog(), "local", true).Init(ctx, identityadmin.AccountInput{Username: *initUsername, DisplayName: *initName, Email: *initEmail, TemporaryPassword: secret, Reason: "offline first administrator initialization"})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"accountId": account.ID, "nextAction": "changePassword"})
	case "audit-read":
		rows, err := auditread.Read(ctx, db, *tenant, *globalAudit, *afterEvent, *scanLimit)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(rows)
	case "customer-import-scan", "customer-import-check", "customer-import-apply":
		if err := migrate.Check(ctx, db); err != nil {
			return err
		}
		if command == "customer-import-scan" {
			report, err := customerimport.Scan(ctx, db, *afterID, *scanLimit)
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(report)
		}
		report, err := customerimport.Run(ctx, db, *plan, *planSHA, command == "customer-import-apply")
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	case "install":
		return migrate.Install(ctx, db)
	case "migrate":
		return migrate.Apply(ctx, db)
	case "check":
		return migrate.Check(ctx, db)
	case "attachment-import-check", "attachment-import-apply":
		if err := migrate.Check(ctx, db); err != nil {
			return err
		}
		report, err := attachmentimport.Run(ctx, db, *plan, *sourceRoot, *planSHA, command == "attachment-import-apply")
		if err != nil {
			return err
		}
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)

	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) > 1 && (os.Args[1] == "tunnel-domain" || os.Args[1] == "module-enable" || os.Args[1] == "module-disable" || os.Args[1] == "tunnel-agent-catalog-plan" || os.Args[1] == "tunnel-agent-catalog-apply" || os.Args[1] == "tunnel-health-owner-permission-plan" || os.Args[1] == "tunnel-health-owner-permission-apply" || os.Args[1] == "tunnel-owner-permission-plan" || os.Args[1] == "tunnel-owner-permission-apply" || os.Args[1] == "agent-build-stamp" || os.Args[1] == "tunnel-entry-plan" || os.Args[1] == "tunnel-entry-apply" || os.Args[1] == "advanced-check" || os.Args[1] == "identity-sessions-reset" || os.Args[1] == "tunnel-restore-reset" || os.Args[1] == "init" || os.Args[1] == "audit-read" || os.Args[1] == "attachment-import-check" || os.Args[1] == "attachment-import-apply" || os.Args[1] == "customer-import-scan" || os.Args[1] == "customer-import-check" || os.Args[1] == "customer-import-apply") {
		return
	}
	fmt.Println("starter operation completed")
}
