// Package identityhttp is the explicit HTTP boundary for Starter governance.
package identityhttp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func decode(c *gin.Context, in any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil || httpinput.Decode(data, in) != nil {
		respond(c, nil, access.ErrInvalid)
		return false
	}
	return true
}
func respond(c *gin.Context, data any, e error) {
	c.Header("Cache-Control", "no-store")
	if e == nil {
		c.JSON(200, gin.H{"code": 0, "data": data})
		return
	}
	status, msg := 503, "服务暂不可用，请稍后重试"
	switch {
	case errors.Is(e, identity.ErrAccountChanged):
		c.AbortWithStatusJSON(http.StatusPreconditionFailed, gin.H{
			"code": http.StatusPreconditionFailed, "error": gin.H{"key": "account_changed"},
			"msg": "账号或登录方式已变化，请重新确认登录",
		})
		return
	case errors.Is(e, passwordauth.ErrInvalidCurrentPassword):
		status, msg = 400, "当前密码不正确"
	case errors.Is(e, passwordauth.ErrPasswordUnchanged):
		status, msg = 400, "新密码不能与当前密码（含临时密码）相同"
	case errors.Is(e, identity.ErrUnauthenticated), errors.Is(e, oidcclient.ErrUnauthenticated):
		status, msg = 401, "登录已失效，请重新登录"
	case errors.Is(e, access.ErrForbidden), errors.Is(e, identitystore.ErrForbidden):
		status, msg = 403, "你没有执行此操作的权限"
	case errors.Is(e, access.ErrInvalid), errors.Is(e, oidcclient.ErrInvalid), errors.Is(e, identitystore.ErrInvalid):
		status, msg = 400, "输入不符合要求，请检查后重试"
	case errors.Is(e, access.ErrNotFound), errors.Is(e, identitystore.ErrNotFound):
		status, msg = 404, "记录不存在或不在当前空间"
	case errors.Is(e, access.ErrConflict), errors.Is(e, identitystore.ErrConflict):
		status, msg = 409, "状态已变化或操作冲突，请刷新后核对；草稿已保留"
	}
	body := gin.H{"code": status, "msg": msg}
	if status == 409 {
		body["identityCode"] = "version_conflict"
	}
	if code := access.ReasonCode(e); code != "" {
		body["identityCode"] = code
	}
	if errors.Is(e, passwordauth.ErrInvalidCurrentPassword) {
		body["identityCode"] = "invalid_current_password"
	}
	if errors.Is(e, passwordauth.ErrPasswordUnchanged) {
		body["identityCode"] = "password_unchanged"
	}
	var protection *identityadmin.ProtectionError
	if errors.As(e, &protection) {
		body["identityCode"] = "last_owner_or_admin"
		body["msg"] = "操作会撤掉最后一位所有者或平台管理员，请先完成交接"
		if protection.LoginPath {
			body["identityCode"] = "last_login_path"
			body["msg"] = "操作会导致没有可登录的平台管理员，请先验证其他登录方式"
		}
		if strings.Contains(c.FullPath(), "/platform/") {
			body["data"] = gin.H{"handoverTenants": protection.Tenants}
		}
	}
	c.AbortWithStatusJSON(status, body)
}
func page(c *gin.Context) (int, int, bool) {
	limit, offset := 25, 0
	var e error
	if c.Query("limit") != "" {
		limit, e = strconv.Atoi(c.Query("limit"))
		if e != nil {
			respond(c, nil, access.ErrInvalid)
			return 0, 0, false
		}
	}
	if c.Query("offset") != "" {
		offset, e = strconv.Atoi(c.Query("offset"))
		if e != nil {
			respond(c, nil, access.ErrInvalid)
			return 0, 0, false
		}
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 100000 {
		respond(c, nil, access.ErrInvalid)
		return 0, 0, false
	}
	return limit, offset, true
}
func auditFilter(c *gin.Context) (identityadmin.AuditFilter, bool) {
	f := identityadmin.AuditFilter{Resource: c.Query("resourceId"), Actor: c.Query("actor"), Action: c.Query("action")}
	for _, v := range []struct {
		name   string
		target **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if raw := c.Query(v.name); raw != "" {
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				respond(c, nil, access.ErrInvalid)
				return f, false
			}
			*v.target = &t
		}
	}
	return f, true
}

func self(a *identityadmin.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		v, err := a.Self(c.Request.Context())
		respond(c, v, err)
	}
}

// Register mounts identity governance. enabled is evaluated per request so an
// online-toggled module appears or disappears without a restart.
func Register(g *gin.RouterGroup, a *identityadmin.Service, p *providers.Service, searchLimit gin.HandlerFunc, enabled func(context.Context) []string, log *zap.Logger) {
	g.GET("/me", self(a))
	g.GET("/capabilities", func(c *gin.Context) {
		v, e := a.Capabilities(c.Request.Context())
		if e == nil {
			v.EnabledModules = append([]string{}, enabled(c.Request.Context())...)
		}
		respond(c, v, e)
	})
	g.GET("/identity-catalog", func(c *gin.Context) { respond(c, a.Catalog(), nil) })
	g.GET("/platform/accounts", func(c *gin.Context) {
		l, o, ok := page(c)
		if !ok {
			return
		}
		v, e := a.Accounts(c.Request.Context(), c.Query("q"), l, o)
		respond(c, v, e)
	})
	g.POST("/platform/accounts", func(c *gin.Context) {
		var in identityadmin.AccountInput
		if !decode(c, &in) {
			return
		}
		v, e := a.CreateAccount(c.Request.Context(), "", in)
		respond(c, v, e)
	})
	g.GET("/platform/accounts/:id", func(c *gin.Context) { v, e := a.Account(c.Request.Context(), c.Param("id")); respond(c, v, e) })
	g.PATCH("/platform/accounts/:id", func(c *gin.Context) {
		var in identityadmin.AccountStateInput
		if !decode(c, &in) {
			return
		}
		v, e := a.SetAccountEnabled(c.Request.Context(), c.Param("id"), in)
		respond(c, v, e)
	})
	g.POST("/platform/accounts/:id/reset-password", func(c *gin.Context) {
		var in identityadmin.ResetPasswordInput
		if !decode(c, &in) {
			return
		}
		v, e := a.ResetPassword(c.Request.Context(), c.Param("id"), in)
		respond(c, v, e)
	})
	g.GET("/platform/accounts/:id/identities", func(c *gin.Context) {
		v, e := a.Identities(c.Request.Context(), c.Param("id"), false)
		respond(c, v, e)
	})
	g.DELETE("/platform/accounts/:id/identities/:identityID", func(c *gin.Context) {
		var in identityadmin.UnlinkInput
		if !decode(c, &in) {
			return
		}
		respond(c, nil, a.Unlink(c.Request.Context(), c.Param("id"), c.Param("identityID"), in))
	})
	g.GET("/platform/accounts/:id/tenants", func(c *gin.Context) {
		v, e := a.AccountTenants(c.Request.Context(), c.Param("id"))
		respond(c, v, e)
	})
	g.GET("/platform/accounts/:id/assignments", func(c *gin.Context) {
		v, e := a.PlatformAssignments(c.Request.Context(), c.Param("id"))
		respond(c, v, e)
	})
	g.PUT("/platform/accounts/:id/assignments", func(c *gin.Context) {
		var in identityadmin.PlatformSetInput
		if !decode(c, &in) {
			return
		}
		v, e := a.SetPlatformAssignments(c.Request.Context(), c.Param("id"), in)
		respond(c, v, e)
	})
	g.GET("/platform/roles", func(c *gin.Context) { v, e := a.PlatformRoles(c.Request.Context()); respond(c, v, e) })
	g.GET("/platform/tenants", func(c *gin.Context) {
		l, o, ok := page(c)
		if !ok {
			return
		}
		v, e := a.Tenants(c.Request.Context(), l, o)
		respond(c, v, e)
	})
	g.GET("/platform/tenant-id-preview", func(c *gin.Context) {
		v, e := a.PreviewTenantID(c.Request.Context(), c.Query("displayName"))
		respond(c, v, e)
	})
	g.POST("/platform/tenants", func(c *gin.Context) {
		var in identityadmin.TenantInput
		if !decode(c, &in) {
			return
		}
		v, e := a.CreateTenant(c.Request.Context(), in)
		respond(c, v, e)
	})
	g.GET("/platform/tenants/:tenantID", func(c *gin.Context) {
		v, e := a.Tenant(c.Request.Context(), c.Param("tenantID"), true)
		respond(c, v, e)
	})
	g.PATCH("/platform/tenants/:tenantID", func(c *gin.Context) {
		var in identityadmin.TenantUpdate
		if !decode(c, &in) {
			return
		}
		v, e := a.UpdateTenant(c.Request.Context(), c.Param("tenantID"), true, in)
		respond(c, v, e)
	})
	for _, owner := range []bool{false, true} {
		path := "/platform/tenants/:tenantID/members"
		if owner {
			path = "/platform/tenants/:tenantID/owners"
		}
		g.POST(path, func(c *gin.Context) {
			var in identityadmin.AppointmentInput
			if !decode(c, &in) {
				return
			}
			v, e := a.PlatformAppoint(c.Request.Context(), c.Param("tenantID"), owner, in)
			respond(c, v, e)
		})
	}
	g.GET("/platform/providers", func(c *gin.Context) { v, e := p.List(c.Request.Context()); respond(c, v, e) })
	g.GET("/platform/providers/:id", func(c *gin.Context) { v, e := p.Get(c.Request.Context(), c.Param("id")); respond(c, v, e) })
	providerLimit := NewLimiter(10*time.Second, 6).Middleware()
	g.POST("/platform/providers/test", providerLimit, func(c *gin.Context) {
		var in providers.TestInput
		if !decode(c, &in) {
			return
		}
		v, e := p.Test(c.Request.Context(), in)
		respond(c, v, e)
	})
	g.POST("/platform/providers", providerLimit, func(c *gin.Context) {
		var in struct {
			ID string `json:"id"`
			providers.SaveInput
		}
		if !decode(c, &in) {
			return
		}
		v, e := p.Save(c.Request.Context(), in.ID, in.SaveInput, false)
		respond(c, v, e)
	})
	g.PATCH("/platform/providers/:id", providerLimit, func(c *gin.Context) {
		var in providers.SaveInput
		if !decode(c, &in) {
			return
		}
		v, e := p.Save(c.Request.Context(), c.Param("id"), in, false)
		respond(c, v, e)
	})
	g.POST("/platform/providers/:id/enable", providerLimit, func(c *gin.Context) {
		var in providers.SaveInput
		if !decode(c, &in) {
			return
		}
		v, e := p.Save(c.Request.Context(), c.Param("id"), in, true)
		respond(c, v, e)
	})
	g.POST("/platform/providers/:id/disable", providerLimit, func(c *gin.Context) {
		var in providers.StateInput
		if !decode(c, &in) {
			return
		}
		respond(c, nil, p.Disable(c.Request.Context(), c.Param("id"), in))
	})
	g.GET("/platform/audit", func(c *gin.Context) {
		l, o, ok := page(c)
		if !ok {
			return
		}
		f, ok := auditFilter(c)
		if !ok {
			return
		}
		v, e := a.AuditEvents(c.Request.Context(), "", f, l, o)
		respond(c, v, e)
	})
	g.GET("/tenants/:tenantID", func(c *gin.Context) {
		v, e := a.Tenant(c.Request.Context(), c.Param("tenantID"), false)
		respond(c, v, e)
	})
	g.PATCH("/tenants/:tenantID", func(c *gin.Context) {
		var in identityadmin.TenantUpdate
		if !decode(c, &in) {
			return
		}
		v, e := a.UpdateTenant(c.Request.Context(), c.Param("tenantID"), false, in)
		respond(c, v, e)
	})
	g.GET("/tenants/:tenantID/account-search", searchLimit, func(c *gin.Context) {
		l, o, ok := page(c)
		if !ok {
			return
		}
		v, e := a.SearchAccounts(c.Request.Context(), c.Param("tenantID"), c.Query("q"), l, o)
		// Do not log q, display names, emails or raw account results.
		if log != nil {
			actor, _ := identity.FromContext(c.Request.Context())
			log.Info("starter_account_directory_search", zap.String("actor", actor.Subject), zap.String("tenant", c.Param("tenantID")), zap.Int("resultCount", len(v)), zap.Bool("allowed", e == nil))
		}
		respond(c, v, e)
	})
	g.POST("/tenants/:tenantID/accounts", func(c *gin.Context) {
		var in identityadmin.AccountInput
		if !decode(c, &in) {
			return
		}
		v, e := a.CreateAccount(c.Request.Context(), c.Param("tenantID"), in)
		respond(c, v, e)
	})
	g.GET("/tenants/:tenantID/members", func(c *gin.Context) {
		l, o, ok := page(c)
		if !ok {
			return
		}
		v, e := a.Members(c.Request.Context(), c.Param("tenantID"), l, o)
		respond(c, v, e)
	})
	g.POST("/tenants/:tenantID/members", func(c *gin.Context) {
		var in identityadmin.AddMemberInput
		if !decode(c, &in) {
			return
		}
		v, e := a.AddMember(c.Request.Context(), c.Param("tenantID"), in)
		respond(c, v, e)
	})
	for _, remove := range []bool{false, true} {
		method := http.MethodPatch
		if remove {
			method = http.MethodDelete
		}
		g.Handle(method, "/tenants/:tenantID/members/:mid", func(c *gin.Context) {
			var in identityadmin.MemberStateInput
			if !decode(c, &in) {
				return
			}
			v, e := a.SetMember(c.Request.Context(), c.Param("tenantID"), c.Param("mid"), in, remove)
			respond(c, v, e)
		})
	}
	g.GET("/tenants/:tenantID/members/:mid/assignments", func(c *gin.Context) {
		v, e := a.MemberAssignments(c.Request.Context(), c.Param("tenantID"), c.Param("mid"))
		respond(c, v, e)
	})
	g.PUT("/tenants/:tenantID/members/:mid/assignments", func(c *gin.Context) {
		var in identityadmin.AssignmentsInput
		if !decode(c, &in) {
			return
		}
		v, e := a.SetAssignments(c.Request.Context(), c.Param("tenantID"), c.Param("mid"), in)
		respond(c, v, e)
	})
	g.GET("/tenants/:tenantID/roles", func(c *gin.Context) { v, e := a.Roles(c.Request.Context(), c.Param("tenantID")); respond(c, v, e) })
	g.POST("/tenants/:tenantID/roles", func(c *gin.Context) {
		var in identityadmin.RoleInput
		if !decode(c, &in) {
			return
		}
		v, e := a.SaveRole(c.Request.Context(), c.Param("tenantID"), "", in, false)
		respond(c, v, e)
	})
	g.POST("/tenants/:tenantID/role-preview", func(c *gin.Context) {
		var in struct {
			ID string `json:"id"`
			identityadmin.RoleInput
		}
		if !decode(c, &in) {
			return
		}
		v, e := a.PreviewRole(c.Request.Context(), c.Param("tenantID"), in.ID, in.RoleInput)
		respond(c, v, e)
	})
	for _, remove := range []bool{false, true} {
		method := http.MethodPatch
		if remove {
			method = http.MethodDelete
		}
		g.Handle(method, "/tenants/:tenantID/roles/:rid", func(c *gin.Context) {
			var in identityadmin.RoleInput
			if !decode(c, &in) {
				return
			}
			v, e := a.SaveRole(c.Request.Context(), c.Param("tenantID"), c.Param("rid"), in, remove)
			respond(c, v, e)
		})
	}
	g.GET("/tenants/:tenantID/audit", func(c *gin.Context) {
		l, o, ok := page(c)
		if !ok {
			return
		}
		f, ok := auditFilter(c)
		if !ok {
			return
		}
		v, e := a.AuditEvents(c.Request.Context(), c.Param("tenantID"), f, l, o)
		respond(c, v, e)
	})
}
