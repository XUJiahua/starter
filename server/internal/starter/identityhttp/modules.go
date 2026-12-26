package identityhttp

import (
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"github.com/gin-gonic/gin"
)

// ModuleController applies an online module decision. Available reports whether
// the deployment prepared the module; Apply prepares or releases runtime
// resources around commit, which persists the decision and its audit event.
type ModuleController interface {
	Available(id string) bool
	Tunnel() (console string, checker *tunneldomain.Checker, running bool)
	NoAgentBuild() bool
	Apply(id string, in identityadmin.ModuleStateInput, commit func() error) error
}

// RegisterModules mounts platform module state. Every request rechecks the
// platform keys; capabilities are never trusted.
func RegisterModules(g *gin.RouterGroup, a *identityadmin.Service, controller ModuleController) {
	limit := NewLimiter(10*time.Second, 6).Middleware()
	project := func(state *identityadmin.ModuleState) {
		console, _, running := controller.Tunnel()
		state.Running = running
		state.LocalConsole = strings.HasPrefix(console, "http://")
		state.NoAgentBuild = controller.NoAgentBuild()
		if state.CheckedOrigin != console {
			state.DomainCheck = ""
			state.CheckedAt = nil
		}
	}
	g.GET("/platform/modules", func(c *gin.Context) {
		v, e := a.Modules(c.Request.Context(), controller.Available)
		for i := range v {
			project(&v[i])
		}
		respond(c, v, e)
	})
	g.POST("/platform/modules/tunnel/domain", NewLimiter(10*time.Second, 4).Middleware(), func(c *gin.Context) {
		var in identityadmin.TunnelDomainInput
		if !decode(c, &in) {
			return
		}
		console, checker, _ := controller.Tunnel()
		state, err := a.CheckTunnelDomain(c.Request.Context(), in, console, checker)
		project(&state)
		respond(c, state, err)
	})
	g.POST("/platform/modules/:id/state", limit, func(c *gin.Context) {
		var in identityadmin.ModuleStateInput
		if !decode(c, &in) {
			return
		}
		ctx, id := c.Request.Context(), c.Param("id")
		// Check authority before enabling builds any runtime resource.
		if e := a.Require(ctx, a.DB().WithContext(ctx), "", "platform.modules.read", "platform.modules.manage"); e != nil {
			respond(c, nil, e)
			return
		}
		if !controller.Available(id) {
			respond(c, nil, access.Because("module_unavailable", access.ErrConflict))
			return
		}
		var out identityadmin.ModuleState
		e := controller.Apply(id, in, func() error {
			var err error
			out, err = a.SetModuleEnabled(ctx, id, in)
			return err
		})
		project(&out)
		respond(c, out, e)
	})
}
