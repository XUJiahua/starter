// starterdev serves a local disposable database. Schema and accounts are offline operations.
package main

import (
	"context"
	"fmt"
	"github.com/XUJiahua/starter/server/config"
	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/runtime"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net"
	"net/http"
	"os"
	"strconv"
)

func openDatabase(dsn string) (*gorm.DB, error) {
	return gorm.Open(starterdb.SQLite(dsn), &gorm.Config{Logger: logger.Discard})
}

func run() error {
	dsn := os.Getenv("STARTER_DATABASE_DSN")
	if dsn == "" {
		return fmt.Errorf("STARTER_DATABASE_DSN must select a disposable local SQLite database")
	}
	db, err := openDatabase(dsn)
	if err != nil {
		return fmt.Errorf("database unavailable")
	}
	if err = migrate.Check(context.Background(), db); err != nil {
		return err
	}
	cfg := config.Server{System: config.System{DbType: "sqlite", DisableAutoMigrate: true}, Starter: config.Starter{Environment: "development", Projects: true, HeaderOnly: true, Customers: true, Attachments: true, MemberManagement: true, Modules: []string{"workorders"}}}
	// Online providers live in the DB; only deployment trust settings use env.
	cfg.Starter.Auth.Mode = os.Getenv("STARTER_AUTH_MODE")
	cfg.Starter.OIDC.PublicBaseURL = os.Getenv("STARTER_PUBLIC_BASE_URL")
	if err = cfg.ValidateStarter(modules.Names()...); err != nil {
		return err
	}
	listen := os.Getenv("STARTER_LISTEN")
	if listen == "" {
		listen = "127.0.0.1:8888"
	}
	host, port, err := net.SplitHostPort(listen)
	number, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || host != "127.0.0.1" || number < 1025 || number > 65535 {
		return fmt.Errorf("STARTER_LISTEN requires an explicit loopback development port")
	}
	// Vite proxies /api to this exact loopback Host. Development HTTP can
	// exercise management, never a public tunnel or machine endpoints.
	cfg.Starter.Tunnel.ConsoleURL = "http://" + listen
	cfg.Starter.Tunnel.NoAgentBuild = true
	app, err := runtime.NewApplication(db, cfg, zap.NewNop())
	if err != nil {
		return err
	}
	defer app.Close(context.Background())
	return http.ListenAndServe(listen, app.Handler)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
