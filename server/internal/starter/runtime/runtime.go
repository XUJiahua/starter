// Package runtime composes the independent Starter HTTP application.
package runtime

import (
	"context"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/buildmeta"
	"github.com/XUJiahua/starter/server/internal/starter/dbmetrics"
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
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"github.com/XUJiahua/starter/server/internal/starter/webui"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type Runtime struct {
	DB       *gorm.DB
	Config   config.Server
	Log      *zap.Logger
	toggle   *tunnelSwitch
	identity *applicationIdentity
}
type applicationIdentity struct {
	auth      *identityhttp.Auth
	admin     *identityadmin.Service
	providers *providers.Service
}

// New preserves the original engine-only API for the base product. A prepared
// tunnel deployment must own its outer handler and shutdown lifecycle.
func New(db *gorm.DB, cfg config.Server, log *zap.Logger) (*gin.Engine, error) {
	if cfg.Starter.Tunnel.ConsoleURL != "" {
		return nil, fmt.Errorf("prepared tunnel requires lifecycle-aware NewApplication")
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
	toggle  *tunnelSwitch
}

func (a *Application) ConfigureServer(server *http.Server) {
	if a.toggle == nil {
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
	if a.toggle != nil {
		a.toggle.Drain()
	}
}

// OwnershipLost signals a fatal loss of the split gateway session. On all
// other roles the nil channel disables the corresponding select case.
func (a *Application) OwnershipLost() <-chan struct{} {
	if a.toggle == nil || a.toggle.owner == nil {
		return nil
	}
	return a.toggle.owner.lost
}

func (a *Application) Close(ctx context.Context) error {
	if a.toggle != nil {
		defer a.toggle.owner.release()
		return a.toggle.Close(ctx)
	}
	return nil
}

func NewApplication(db *gorm.DB, cfg config.Server, log *zap.Logger) (*Application, error) {
	if err := cfg.ValidateRuntimeRole(); err != nil {
		return nil, err
	}
	role := cfg.Starter.RuntimeRole
	if (role == config.Core || role == config.Gateway) && db.Dialector.Name() != "postgres" {
		return nil, fmt.Errorf("split deployment requires PostgreSQL")
	}
	if role == config.Gateway {
		// Do not even construct ordinary business handlers or check their grants.
		cfg.Starter.Projects = false
		cfg.Starter.Customers = false
		cfg.Starter.Attachments = false
		cfg.Starter.WebUI = false
		cfg.Starter.Modules = nil
	}
	if cfg.Starter.Tunnel.ConsoleURL != "" {
		if cfg.Starter.Tunnel.AgentCatalogFile != "" && cfg.Starter.Tunnel.AgentBundleDirectory != "" {
			return nil, fmt.Errorf("tunnel agent catalogue and single bundle are mutually exclusive")
		}
		dev := cfg.Starter.Environment == "development" && cfg.System.RouterPrefix == "" && strings.HasPrefix(cfg.Starter.Tunnel.ConsoleURL, "http://127.0.0.1:")
		if !dev && (cfg.System.RouterPrefix != "/api" || (cfg.Starter.Auth.EffectiveMode() != "local" && cfg.Starter.OIDC.PublicBaseURL != cfg.Starter.Tunnel.ConsoleURL+"/api")) {
			return nil, fmt.Errorf("tunnel requires /api and matching control OIDC public base")
		}
		if role != config.Core {
			if e := tunnel.CheckSchema(context.Background(), db); e != nil {
				return nil, e
			}
		}
	}

	if err := migrate.Check(context.Background(), db); err != nil {
		return nil, err
	}
	var database *dbmetrics.Metrics
	if cfg.Starter.Operations {
		var err error
		db, database, err = dbmetrics.Instrument(db)
		if err != nil {
			return nil, err
		}
	}
	r := &Runtime{DB: db, Config: cfg, Log: log}
	auth, admin, providerService, e := r.identityServices()
	if e != nil {
		return nil, fmt.Errorf("starter OIDC initialization failed")
	}
	r.identity = &applicationIdentity{auth: auth, admin: admin, providers: providerService}
	if role != config.Core && cfg.Starter.Tunnel.ConsoleURL != "" {
		boundary := newGatewayAuthentication(auth)
		options := tunnel.ModuleOptions{GatewayAdmissionMilliseconds: cfg.Starter.Tunnel.GatewayAdmissionMilliseconds, Build: agentmeta.Current(), Observe: func(event tunnel.ModuleEvent) {
			if log != nil {
				log.Info("tunnel_event", zap.Time("at", event.At), zap.String("kind", event.Kind), zap.String("reason", event.Reason), zap.String("agent_id", event.AgentID), zap.Int64("generation", event.Generation), zap.Uint64("connection", event.Connection), zap.String("request_id", event.RequestID), zap.String("proxy_error_class", event.ProxyErrorClass), zap.String("request_context", event.RequestContextState), zap.String("root_context", event.RootContextState), zap.String("lease_state", event.LeaseState), zap.String("lease_reason", event.LeaseReason), zap.String("transport_operation", event.TransportOperation), zap.String("session_context", event.SessionContextState), zap.String("stream_context", event.StreamContextState), zap.String("connection_error_class", event.ConnectionErrorClass), zap.String("upstream_dial_state", event.UpstreamDialState), zap.String("upstream_first_read_error_class", event.UpstreamFirstReadErrorClass), zap.String("upstream_first_write_error_class", event.UpstreamFirstWriteErrorClass), zap.String("upstream_first_io_operation", event.UpstreamFirstIOOperation), zap.String("upstream_local_close_state", event.UpstreamLocalCloseState), zap.String("authorization_context", event.ContextState), zap.Float64("reference_ms", event.Authorization.ReferenceMS), zap.Float64("verification_ms", event.Authorization.VerificationMS), zap.Float64("decision_ms", event.Authorization.DecisionMS), zap.Int("provider_status", event.ProviderStatus), zap.Uint32("provider_protocol_code", event.ProviderProtocolCode), zap.String("provider_protocol", event.ProviderProtocol), zap.Bool("provider_reused", event.ProviderReused), zap.Bool("provider_idle", event.ProviderIdle), zap.Int32("provider_connections", event.ProviderConnections))
			}
		}, ConsoleURL: cfg.Starter.Tunnel.ConsoleURL, SharedExampleHash: buildmeta.SharedExampleHash, SharedEntryDigests: cfg.Starter.Tunnel.SharedEntryDigests, Capture: boundary.Capture, Verify: boundary.Verify}
		build := func(version int64, managementOnly bool) (*tunnel.Module, error) {
			ctx := context.Background()
			state, err := identityadmin.TunnelState(ctx, db)
			if err != nil {
				return nil, err
			}
			if version != state.Version {
				return nil, access.ErrConflict
			}
			current := options
			if state.DomainSuffix != "" {
				if state.Catalog || (!managementOnly && (state.DomainCheck != tunneldomain.Passed || state.CheckedAt == nil || state.CheckedOrigin != options.ConsoleURL)) {
					return nil, access.Because("domain_not_ready", access.ErrConflict)
				}
				current.Suffix = state.DomainSuffix
				current.ManagementOnly = managementOnly
			} else {
				// Operator reviewed catalogues, including shared OIDC routes, remain
				// exact, read-only and disjoint from the online wildcard namespace.
				if !state.Catalog || managementOnly {
					return nil, access.Because("domain_required", access.ErrConflict)
				}
				if !strings.HasPrefix(options.ConsoleURL, "https://") {
					return nil, access.Because("domain_https_required", access.ErrConflict)
				}
				if err := db.Model(&tunnel.Entry{}).Where("enabled=TRUE").Order("public_host").Limit(tunneldomain.MaxCatalogHosts+1).Pluck("public_host", &current.CatalogHosts).Error; err != nil {
					return nil, err
				}
			}
			if !managementOnly && cfg.Starter.Tunnel.NoAgentBuild {
				return nil, access.Because("domain_no_agent", access.ErrConflict)
			}
			if path := cfg.Starter.Tunnel.AgentCatalogFile; path != "" {
				current.AgentCatalog, err = agentartifact.LoadCatalogFile(path)
				if err != nil {
					return nil, access.Because("domain_catalog_unavailable", access.ErrConflict)
				}
			}
			if dir := cfg.Starter.Tunnel.AgentBundleDirectory; !managementOnly && dir != "" {
				current.AgentBundle, err = agentartifact.Load(dir, agentmeta.Current())
				if err != nil {
					return nil, access.Because("domain_no_agent", access.ErrConflict)
				}
			}
			return tunnel.PrepareModule(ctx, db, current)
		}
		console, e := url.Parse(cfg.Starter.Tunnel.ConsoleURL)
		if e != nil || console.Host == "" {
			return nil, fmt.Errorf("invalid console origin")
		}
		r.toggle = newTunnelSwitch(build, console)
		if role == config.Gateway {
			owner, err := claimGateway(db)
			if err != nil {
				return nil, err
			}
			r.toggle.owner = owner
		}
		r.toggle.noAgentBuild = cfg.Starter.Tunnel.NoAgentBuild
		if len(cfg.Starter.Tunnel.SharedEntryDigests) != 0 {
			auth.OnLogout = r.toggle.RevokeSource
		}
	}
	success := false
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if !success && r.toggle != nil {
			r.toggle.Close(ctx)
			r.toggle.owner.release()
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
		observer, err = runtimehttp.New(os.Getenv(cfg.Starter.ObserveTokenEnv), log, database)
		if err != nil {
			return nil, err
		}
		engine.Use(observer.Middleware())
	}
	routes, err := modules.Routes(db, cfg.Starter.Modules)
	if err != nil {
		return nil, err
	}
	if r.toggle != nil {
		routes = append(routes, r.toggle.Routes()...)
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
	app := &Application{Engine: engine, Handler: engine, toggle: r.toggle}
	if role == config.Core {
		console, err := tunnel.ConsoleOrigin(cfg.Starter.Tunnel.ConsoleURL)
		if err != nil {
			return nil, err
		}
		app.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Host != console.Host {
				http.NotFound(w, req)
				return
			}
			engine.ServeHTTP(w, req)
		})
	}
	if r.toggle != nil {
		r.toggle.console = engine
		app.Handler = r.toggle.Handler()
		// Restore the last recorded decision; a failed start stays disabled
		// (fail closed) and is reported, it does not block the console.
		state, e := identityadmin.TunnelState(context.Background(), db)
		if e != nil {
			return nil, e
		}
		if state.Enabled {
			if e = r.toggle.Restore(state); e != nil && log != nil {
				log.Error("tunnel_restore_failed", zap.Error(e))
			}
		}
	}
	if role == config.Gateway {
		owner := r.toggle.owner
		if !owner.check(context.Background()) {
			return nil, errGatewayOwner
		}
		owner.watch(r.toggle)
		app.Handler = owner.protect(app.Handler)
	}
	success = true
	return app, nil
}
