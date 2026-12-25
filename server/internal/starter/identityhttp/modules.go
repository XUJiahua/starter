package identityhttp

import (
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/gin-gonic/gin"
)

// ModuleController applies an online module decision. Available reports whether
// the deployment prepared the module; Apply prepares or releases runtime
// resources around commit, which persists the decision and its audit event.
type ModuleController interface {
	Available(id string) bool
	Apply(id string, enabled bool, commit func() error) error
}

// RegisterModules mounts platform module state. Every request rechecks the
// platform keys; capabilities are never trusted.
func RegisterModules(g *gin.RouterGroup, a *identityadmin.Service, controller ModuleController) {
	limit := NewLimiter(10*time.Second, 6).Middleware()
	g.GET("/platform/modules", func(c *gin.Context) {
		v, e := a.Modules(c.Request.Context(), controller.Available)
		respond(c, v, e)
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
		e := controller.Apply(id, in.Enabled, func() error {
			var err error
			out, err = a.SetModuleEnabled(ctx, id, in)
			return err
		})
		respond(c, out, e)
	})
}
