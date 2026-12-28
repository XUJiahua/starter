package runtime

import (
	"context"
	"time"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/identityhttp"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
)

func (r *Runtime) registerStarter(engine *gin.Engine, businessRoutes []routecontract.Route) error {
	auth, admin, providers := r.identity.auth, r.identity.admin, r.identity.providers

	role := r.Config.Starter.RuntimeRole
	if role != config.Gateway {
		auth.Register(engine.Group(r.Config.System.RouterPrefix))
	}
	group := engine.Group(r.Config.System.RouterPrefix + "/starter")
	group.Use(auth.Authentication(false))
	if role != config.Core {
		identityhttp.RegisterModules(group, admin, runtimeModules{r.toggle})
	}
	if role == config.Gateway {
		routecontract.Register(group.Group(""), businessRoutes)
		return nil
	}
	enabled := []string{"identity", "platform", "members", "roles", "tenant", "audit"}
	if r.Config.Starter.Projects {
		enabled = append(enabled, "projects")
	}
	if r.Config.Starter.Customers {
		enabled = append(enabled, "customers")
	}
	if r.Config.Starter.Attachments {
		enabled = append(enabled, "attachments")
	}
	enabled = append(enabled, r.Config.Starter.Modules...)
	modulesNow := func(ctx context.Context) []string {
		if (r.toggle != nil && r.toggle.Enabled()) || (role == config.Core && gatewayRunning(ctx, r.DB)) {
			return append(append([]string{}, enabled...), "tunnel")
		}
		return enabled
	}
	identityhttp.Register(group, admin, providers, identityhttp.NewLimiter(2*time.Second, 15).Middleware(), modulesNow, r.Log)
	if r.Config.Starter.Projects {
		projects.RegisterBusiness(group, projects.New(r.DB))
	}
	if r.Config.Starter.Customers {
		customers.Register(group, customers.New(r.DB))
	}
	if r.Config.Starter.Attachments {
		attachments.Register(group, attachments.New(r.DB))
	}
	routecontract.Register(group.Group(""), businessRoutes)
	return nil
}
