// Package runtime composes the independent Starter HTTP application.
package runtime

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/buildmeta"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identityhttp"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/XUJiahua/starter/server/internal/starter/runtimehttp"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/webui"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type Runtime struct {
	DB       *gorm.DB
	Config   config.Server
	Log      *zap.Logger
	Tunnel   *tunnel.Module
	toggle   *tunnelSwitch
	identity *applicationIdentity
}
type applicationIdentity struct {
	auth      *identityhttp.Auth
	admin     *identityadmin.Service
	providers *providers.Service
}

// New preserves the original engine-only API for the base product. Enabled
// tunnel deployments must own its outer handler and shutdown lifecycle.
func New(db *gorm.DB, cfg config.Server, log *zap.Logger) (*gin.Engine, error) {
	if cfg.Starter.Tunnel.Enabled {
		return nil, fmt.Errorf("enabled tunnel requires lifecycle-aware NewApplication")
	}
	app, e := NewApplication(db, cfg, log)
	if e != nil {
		return nil, e
	}
	return app.Engine, nil
}

type Application struct {
	Engine  *gin.Engine
	Handler http.Handler
	module  *tunnel.Module
	toggle  *tunnelSwitch
}

func (a *Application) ConfigureServer(server *http.Server) {
	if a.module == nil && a.toggle == nil {
		return
	}
	previous := server.ConnContext
	server.ConnContext = func(ctx context.Context, conn net.Conn) context.Context {
		if previous != nil {
			ctx = previous(ctx, conn)
		}
		return tunnel.ConnectionContext(ctx, conn)
	}
}
func (a *Application) Drain() {
	if a.module != nil {
		a.module.Drain()
	}
	if a.toggle != nil {
		a.toggle.Drain()
	}
}
func (a *Application) Close(ctx context.Context) error {
	if a.module != nil {
		return a.module.Close(ctx)
	}
	if a.toggle != nil {
		return a.toggle.Close(ctx)
	}
	return nil
}

func NewApplication(db *gorm.DB, cfg config.Server, log *zap.Logger) (*Application, error) {
	if cfg.Starter.Tunnel.Enabled {
		if cfg.Starter.Tunnel.AgentCatalogFile != "" && cfg.Starter.Tunnel.AgentBundleDirectory != "" {
			return nil, fmt.Errorf("tunnel agent catalogue and single bundle are mutually exclusive")
		}
		if !cfg.Starter.Projects || cfg.System.RouterPrefix != "/api" || (cfg.Starter.Auth.EffectiveMode() != "local" && cfg.Starter.OIDC.PublicBaseURL != cfg.Starter.Tunnel.ConsoleURL+"/api") {
			return nil, fmt.Errorf("tunnel requires projects, /api and matching control OIDC public base")
		}
		if e := tunnel.ValidateTopology(cfg.Starter.Tunnel.ConsoleURL, cfg.Starter.Tunnel.ApplicationHosts); e != nil {
			return nil, e
		}
		if e := tunnel.CheckSchema(context.Background(), db); e != nil {
			return nil, e
		}
	}

	if err := migrate.Check(context.Background(), db); err != nil {
		return nil, err
	}
	r := &Runtime{DB: db, Config: cfg, Log: log}
	auth, admin, providerService, e := r.identityServices()
	if e != nil {
		return nil, fmt.Errorf("starter OIDC initialization failed")
	}
	r.identity = &applicationIdentity{auth: auth, admin: admin, providers: providerService}
	if cfg.Starter.Tunnel.Enabled {
		var bundle *agentartifact.Bundle
		var catalog *agentartifact.Catalog
		if cfg.Starter.Tunnel.AgentCatalogFile != "" {
			catalog, e = agentartifact.LoadCatalogFile(cfg.Starter.Tunnel.AgentCatalogFile)
			if e != nil {
				return nil, fmt.Errorf("approved tunnel agent catalogue unavailable")
			}
		}
		if cfg.Starter.Tunnel.AgentBundleDirectory != "" {
			bundle, e = agentartifact.Load(cfg.Starter.Tunnel.AgentBundleDirectory, agentmeta.Current())
			if e != nil {
				return nil, fmt.Errorf("approved tunnel agent artifact unavailable")
			}
		}
		boundary := newGatewayAuthentication(auth)
		options := tunnel.ModuleOptions{GatewayAdmissionMilliseconds: cfg.Starter.Tunnel.GatewayAdmissionMilliseconds, Build: agentmeta.Current(), AgentBundle: bundle, AgentCatalog: catalog, Observe: func(event tunnel.ModuleEvent) {
			if log != nil {
				log.Info("tunnel_event", zap.Time("at", event.At), zap.String("kind", event.Kind), zap.String("reason", event.Reason), zap.String("agent_id", event.AgentID), zap.Int64("generation", event.Generation), zap.Uint64("connection", event.Connection), zap.String("request_id", event.RequestID), zap.String("proxy_error_class", event.ProxyErrorClass), zap.String("request_context", event.RequestContextState), zap.String("root_context", event.RootContextState), zap.String("lease_state", event.LeaseState), zap.String("lease_reason", event.LeaseReason), zap.String("transport_operation", event.TransportOperation), zap.String("session_context", event.SessionContextState), zap.String("stream_context", event.StreamContextState), zap.String("connection_error_class", event.ConnectionErrorClass), zap.String("upstream_dial_state", event.UpstreamDialState), zap.String("upstream_first_read_error_class", event.UpstreamFirstReadErrorClass), zap.String("upstream_first_write_error_class", event.UpstreamFirstWriteErrorClass), zap.String("upstream_first_io_operation", event.UpstreamFirstIOOperation), zap.String("upstream_local_close_state", event.UpstreamLocalCloseState), zap.String("authorization_context", event.ContextState), zap.Float64("reference_ms", event.Authorization.ReferenceMS), zap.Float64("verification_ms", event.Authorization.VerificationMS), zap.Float64("decision_ms", event.Authorization.DecisionMS), zap.Int("provider_status", event.ProviderStatus), zap.Uint32("provider_protocol_code", event.ProviderProtocolCode), zap.String("provider_protocol", event.ProviderProtocol), zap.Bool("provider_reused", event.ProviderReused), zap.Bool("provider_idle", event.ProviderIdle), zap.Int32("provider_connections", event.ProviderConnections))
			}
		}, ConsoleURL: cfg.Starter.Tunnel.ConsoleURL, ApplicationHosts: cfg.Starter.Tunnel.ApplicationHosts, SharedExampleHash: buildmeta.SharedExampleHash, SharedEntryDigests: cfg.Starter.Tunnel.SharedEntryDigests, Capture: boundary.Capture, Verify: boundary.Verify}
		build := func() (*tunnel.Module, error) { return tunnel.NewModule(context.Background(), db, options) }
		if cfg.Starter.Tunnel.OnlineToggle {
			// Online toggle: validate now, start nothing until a platform
			// administrator enables the module (or a persisted decision is restored).
			if e = tunnel.ValidateModuleOptions(options); e != nil {
				return nil, e
			}
			console, e := url.Parse(cfg.Starter.Tunnel.ConsoleURL)
			if e != nil {
				return nil, e
			}
			r.toggle = newTunnelSwitch(build, console.Host, cfg.Starter.Tunnel.ApplicationHosts)
			if len(cfg.Starter.Tunnel.SharedEntryDigests) != 0 {
				auth.OnLogout = r.toggle.RevokeSource
			}
		} else {
			if r.Tunnel, e = build(); e != nil {
				return nil, e
			}
			if len(cfg.Starter.Tunnel.SharedEntryDigests) != 0 {
				auth.OnLogout = r.Tunnel.RevokeSource
			}
		}
	}
	success := false
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if !success && r.Tunnel != nil {
			r.Tunnel.Close(ctx)
		}
		if !success && r.toggle != nil {
			r.toggle.Close(ctx)
		}
	}()
	engine := gin.New()
	engine.NoRoute(func(c *gin.Context) { c.AbortWithStatus(404) })
	if err := engine.SetTrustedProxies(cfg.Starter.TrustedProxies); err != nil {
		return nil, err
	}
	engine.Use(runtimehttp.Correlation())
	engine.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatusJSON(500, gin.H{"code": 500, "msg": "request failed"}) }))
	var observer *runtimehttp.Observer
	if cfg.Starter.Operations {
		var err error
		observer, err = runtimehttp.New(os.Getenv(cfg.Starter.ObserveTokenEnv), log)
		if err != nil {
			return nil, err
		}
		engine.Use(observer.Middleware())
	}
	routes, err := modules.Routes(db, cfg.Starter.Modules)
	if err != nil {
		return nil, err
	}
	if r.Tunnel != nil {
		routes = append(routes, r.Tunnel.ManagementRoutes()...)
	}
	if r.toggle != nil {
		routes = append(routes, r.toggle.Routes()...)
	}
	if r.Tunnel != nil || r.toggle != nil {
		if e := routecontract.Validate(routes); e != nil {
			return nil, e
		}
	}
	public := engine.Group(cfg.System.RouterPrefix)
	public.GET("/health", func(c *gin.Context) { c.JSON(http.StatusOK, "ok") })
	if err := r.registerStarter(engine, routes); err != nil {
		return nil, err
	}
	if err := routecontract.CheckRegistered(engine, cfg.System.RouterPrefix+"/starter", routes); err != nil {
		return nil, err
	}
	if observer != nil {
		observer.Register(engine, r.starterReady)
	}
	if cfg.Starter.WebUI {
		static, err := webui.Routes()
		if err != nil {
			return nil, err
		}
		webui.Register(engine, static)
	}
	app := &Application{Engine: engine, Handler: engine, module: r.Tunnel, toggle: r.toggle}
	if r.Tunnel != nil {
		handler, e := r.Tunnel.Handler(engine)
		if e != nil {
			return nil, e
		}
		app.Handler = handler
	}
	if r.toggle != nil {
		r.toggle.console = engine
		app.Handler = r.toggle.Handler()
		// Restore the last recorded decision; a failed start stays disabled
		// (fail closed) and is reported, it does not block the console.
		enabled, e := identityadmin.ModuleEnabled(context.Background(), db, "tunnel")
		if e != nil {
			return nil, e
		}
		if enabled {
			if e = r.toggle.Restore(); e != nil && log != nil {
				log.Error("tunnel_restore_failed", zap.Error(e))
			}
		}
	}
	success = true
	return app, nil
}
