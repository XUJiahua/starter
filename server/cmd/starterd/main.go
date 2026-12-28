// starterd is the production business runtime. Offline operations live in starterctl.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/buildmeta"
	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/runtime"
	"github.com/gin-gonic/gin"

	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var revision = "development"

func run() (err error) {
	// Never print panic/driver strings: they can contain DSNs, secrets or SQL values.
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("runtime initialization failed; check offline schema and configuration")
		}
	}()
	cfg, err := readConfig(os.Getenv)
	if err != nil {
		return err
	}
	log, err := zap.NewProduction()
	if err != nil {
		return fmt.Errorf("logger initialization failed")
	}
	defer func() { _ = log.Sync() }()
	var dialector gorm.Dialector
	if cfg.Driver == "sqlite" {
		dialector = starterdb.SQLite(cfg.DSN)
	} else {
		dialector = postgres.Open(cfg.DSN)
	}
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return fmt.Errorf("database connection unavailable")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("database pool unavailable")
	}
	defer sqlDB.Close()
	poolSize := 10
	if cfg.Server.Starter.RuntimeRole == config.Gateway {
		poolSize++ // a dedicated session holds the gateway lock for its lifetime
	}
	sqlDB.SetMaxOpenConns(poolSize)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(15 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	// The role check reads PostgreSQL catalogs; SQLite has no roles to constrain.
	if cfg.Driver == "pgsql" {
		err = runtimeRole(ctx, db)
	}
	if err == nil {
		err = migrate.Check(ctx, db)
	}
	cancel()
	if err != nil {
		return fmt.Errorf("offline schema check failed; run starterctl with operator credentials")
	}
	gin.SetMode(gin.ReleaseMode)
	application, err := runtime.NewApplication(db, cfg.Server, log)
	if err != nil {
		return fmt.Errorf("runtime initialization failed")
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if e := application.Close(closeCtx); err == nil && e != nil {
			err = fmt.Errorf("tunnel shutdown incomplete")
		}
	}()
	if err = buildmeta.Register(application.Engine, os.Getenv("STARTER_PREVIEW_INSTANCE")); err != nil {
		return err
	}
	server := &http.Server{Addr: cfg.Listen, Handler: application.Handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	application.ConfigureServer(server)
	stop, cancelStop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancelStop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Info("starterd_ready", zap.String("revision", revision), zap.String("listen", cfg.Listen))
	select {
	case err = <-done:
		if err != http.ErrServerClosed {
			return fmt.Errorf("HTTP listener failed")
		}
		return nil
	case <-application.OwnershipLost():
		err = fmt.Errorf("gateway ownership lost")
	case <-stop.Done():
	}
	application.Drain()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if server.Shutdown(shutdown) != nil {
		return fmt.Errorf("HTTP shutdown timed out")
	}
	return err
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
