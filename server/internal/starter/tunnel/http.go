package tunnel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AgentStatus struct {
	AgentVersion    int64  `json:"agentVersion"`
	ApprovalVersion int64  `json:"approvalVersion"`
	Code            string `json:"code"`
	Stage           string `json:"stage"`
	RequestID       string `json:"requestId"`
	Online          bool   `json:"online"`
	State           string `json:"state"`
}

type ProbeResult struct {
	Online    bool   `json:"online"`
	Reachable bool   `json:"reachable"`
	Code      string `json:"code"`
	RequestID string `json:"requestId"`
}
type HTTPOptions struct {
	HealthCheck    func(context.Context, string, string, HealthCheckInput) (HealthCheckResult, error)
	Diagnostics    func(context.Context, string, string) (ApplicationDiagnosis, error)
	PrepareAgent   func(context.Context, string, string) (AgentPreparation, error)
	Artifact       func(http.ResponseWriter, *http.Request, string, string) error
	VerifyAgent    func(context.Context, string, string, VerifyInput) (VerificationResult, error)
	UnapproveAgent func(context.Context, string, string, int64) error
	Status         func(context.Context, Agent) (AgentStatus, error)
	Capture        func(context.Context, *http.Request) (SessionReference, error)
	Probe          func(context.Context, Application) (ProbeResult, error)
}

func decodeBody(c *gin.Context, dst any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	raw, e := io.ReadAll(c.Request.Body)
	if e != nil {
		return ErrInvalid
	}
	if httpinput.Decode(raw, dst) != nil {
		return ErrInvalid
	}
	return nil
}
func validID(id string) bool {
	u, e := uuid.Parse(id)
	return e == nil && u != uuid.Nil && id == u.String()
}
func send(c *gin.Context, data any, e error) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	if e == nil {
		c.JSON(200, gin.H{"code": 0, "data": data, "msg": "success"})
		return
	}
	status, message := 503, "tunnel unavailable"
	switch {
	case errors.Is(e, identity.ErrUnauthenticated), errors.Is(e, ErrDeviceAuthentication), errors.Is(e, ErrGatewayAuthentication):
		status, message = 401, "authentication required"
	case errors.Is(e, ErrForbidden):
		status, message = 403, "permission denied"
	case errors.Is(e, ErrNotFound):
		status, message = 404, "resource not found"
	case errors.Is(e, ErrInvalid), errors.Is(e, access.ErrInvalid), errors.Is(e, ErrTarget):
		status, message = 400, "invalid tunnel request"
	case errors.Is(e, ErrConflict), errors.Is(e, ErrAdmissionChanged):
		status, message = 409, "resource changed; reload and retry"
	case errors.Is(e, ErrNoTargets):
		status, message = 400, "no enabled targets to verify"
	case errors.Is(e, ErrCapacity):
		status, message = 429, "tunnel capacity reached"
	}
	body := gin.H{"code": status, "data": nil, "msg": message}
	if reason := access.ReasonCode(e); reason != "" {
		body["tunnelCode"] = reason
	}
	c.JSON(status, body)
}
func pagination(c *gin.Context) (int, int, error) {
	limit, e := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if e != nil {
		return 0, 0, ErrInvalid
	}
	offset, e := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if e != nil {
		return 0, 0, ErrInvalid
	}
	return limit, offset, nil
}

// Routes contains authenticated finite tenant routes only. Machine and virtual
// host entries are composed by the lifecycle-aware runtime, never this contract.
func Routes(s *Service, options HTTPOptions) []routecontract.Route {
	group := routecontract.New().Group("/tenants/:tenantID/tunnel")
	group.GET("/domain", func(c *gin.Context) {
		if _, err := permission(c.Request.Context(), s.db, c.Param("tenantID"), "sites", "read"); err != nil {
			send(c, nil, err)
			return
		}
		send(c, gin.H{"suffix": s.options.Suffix, "managementOnly": s.options.ManagementOnly}, nil)
	})
	group.GET("/entries", func(c *gin.Context) {
		rows, e := s.ListEntries(c.Request.Context(), c.Param("tenantID"))
		send(c, rows, e)
	})
	group.GET("/setups", func(c *gin.Context) {
		limit, offset, e := pagination(c)
		if e != nil {
			send(c, nil, e)
			return
		}
		rows, e := s.ListSetups(c.Request.Context(), c.Param("tenantID"), limit, offset)
		send(c, rows, e)
	})
	group.POST("/setups", func(c *gin.Context) {
		var input SetupInput
		if e := decodeBody(c, &input); e != nil {
			send(c, nil, e)
			return
		}
		row, e := s.CreateSetup(c.Request.Context(), c.Param("tenantID"), input)
		send(c, row, e)
	})
	group.GET("/setups/:id", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.GetSetup(c.Request.Context(), c.Param("tenantID"), c.Param("id"), false)
		send(c, row, e)
	})
	group.GET("/setup-requests/:id", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.GetSetup(c.Request.Context(), c.Param("tenantID"), c.Param("id"), true)
		send(c, row, e)
	})
	group.PATCH("/setups/:id", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		var input SetupEdit
		if e := decodeBody(c, &input); e != nil {
			send(c, nil, e)
			return
		}
		row, e := s.UpdateSetup(c.Request.Context(), c.Param("tenantID"), c.Param("id"), input)
		send(c, row, e)
	})

	for _, resource := range []string{"sites", "agents", "applications"} {
		group.GET("/"+resource, func(c *gin.Context) {
			limit, offset, e := pagination(c)
			if e != nil {
				send(c, nil, e)
				return
			}
			tenant := c.Param("tenantID")
			var rows any
			switch resource {
			case "sites":
				rows, e = s.ListSites(c.Request.Context(), tenant, limit, offset)
			case "agents":
				rows, e = s.ListAgents(c.Request.Context(), tenant, limit, offset)
			case "applications":
				rows, e = s.ListApplications(c.Request.Context(), tenant, limit, offset)
			}
			send(c, rows, e)
		})
		group.GET("/"+resource+"/:id", func(c *gin.Context) {
			if !validID(c.Param("id")) {
				send(c, nil, ErrInvalid)
				return
			}
			var row any
			var e error
			switch resource {
			case "sites":
				row, e = s.GetSite(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
			case "agents":
				row, e = s.GetAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
			case "applications":
				row, e = s.GetApplication(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
			}
			send(c, row, e)
		})
		group.DELETE("/"+resource+"/:id", func(c *gin.Context) {
			var body struct {
				Version int64 `json:"version"`
			}
			if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
				send(c, nil, ErrInvalid)
				return
			}
			var e error
			switch resource {
			case "sites":
				e = s.DeleteSite(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version)
			case "agents":
				e = s.DeleteAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version)
			case "applications":
				e = s.DeleteApplication(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version)
			}
			send(c, nil, e)
		})
	}
	group.GET("/sites/:id/agents", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		limit, offset, e := pagination(c)
		if e != nil {
			send(c, nil, e)
			return
		}
		rows, e := s.ListSiteAgents(c.Request.Context(), c.Param("tenantID"), c.Param("id"), limit, offset)
		send(c, rows, e)
	})
	group.GET("/sites/:id/applications", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		limit, offset, e := pagination(c)
		if e != nil {
			send(c, nil, e)
			return
		}
		rows, e := s.ListSiteApplications(c.Request.Context(), c.Param("tenantID"), c.Param("id"), limit, offset)
		send(c, rows, e)
	})
	group.POST("/sites", func(c *gin.Context) {
		var body SiteInput
		if decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.CreateSite(c.Request.Context(), c.Param("tenantID"), body)
		send(c, row, e)
	})
	group.POST("/sites/:siteID/agents", func(c *gin.Context) {
		var body AgentInput
		if !validID(c.Param("siteID")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.CreateAgent(c.Request.Context(), c.Param("tenantID"), c.Param("siteID"), body)
		send(c, row, e)
	})
	group.POST("/sites/:siteID/applications", func(c *gin.Context) {
		var body ApplicationInput
		if !validID(c.Param("siteID")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.CreateApplication(c.Request.Context(), c.Param("tenantID"), c.Param("siteID"), body)
		send(c, row, e)
	})
	group.PATCH("/sites/:id", func(c *gin.Context) {
		var body struct {
			SiteInput
			Version int64 `json:"version"`
		}
		if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.UpdateSite(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.SiteInput, body.Version)
		send(c, row, e)
	})
	group.PATCH("/agents/:id", func(c *gin.Context) {
		var body struct {
			Title   string `json:"title"`
			Enabled bool   `json:"enabled"`
			Version int64  `json:"version"`
		}
		if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.UpdateAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"), AgentInput{Title: body.Title, Enabled: body.Enabled}, body.Version)
		send(c, row, e)
	})
	group.PATCH("/applications/:id", func(c *gin.Context) {
		var body struct {
			Title      string `json:"title"`
			Enabled    bool   `json:"enabled"`
			PublicHost string `json:"publicHost"`
			TargetURL  string `json:"targetURL"`
			Version    int64  `json:"version"`
		}
		if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.UpdateApplication(c.Request.Context(), c.Param("tenantID"), c.Param("id"), ApplicationInput{Title: body.Title, Enabled: body.Enabled, PublicHost: body.PublicHost, TargetURL: body.TargetURL}, body.Version)
		send(c, row, e)
	})
	// A management-only deployment exposes just the CRUD and setup routes
	// above. It cannot issue credentials, start checks or forward traffic.
	if s.options.ManagementOnly {
		return group.Routes()
	}
	registerHealthRoutes(group, s, options)
	group.GET("/agents/:id/status", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		agent, e := s.GetAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		if e != nil {
			send(c, nil, e)
			return
		}
		if options.Status == nil {
			send(c, nil, ErrDraining)
			return
		}
		status, e := options.Status(c.Request.Context(), agent)
		send(c, status, e)
	})
	group.GET("/setups/:id/preparation", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		if options.PrepareAgent == nil {
			send(c, nil, ErrDraining)
			return
		}
		result, err := options.PrepareAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, result, err)
	})
	group.GET("/agents/:id/registration", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		result, err := s.RegistrationStatus(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, result, err)
	})
	group.GET("/applications/:id/diagnostics", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		if options.Diagnostics == nil {
			send(c, nil, ErrDraining)
			return
		}
		result, err := options.Diagnostics(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, result, err)
	})
	group.GET("/agents/:id/artifact", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		if options.Artifact == nil {
			send(c, nil, ErrDraining)
			return
		}
		if err := options.Artifact(c.Writer, c.Request, c.Param("tenantID"), c.Param("id")); err != nil {
			if !c.Writer.Written() {
				send(c, nil, err)
			} else {
				c.Abort()
			}
		}
	})
	group.POST("/agents/:id/verify", func(c *gin.Context) {
		var input VerifyInput
		if !validID(c.Param("id")) || decodeBody(c, &input) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		if options.VerifyAgent == nil {
			send(c, nil, ErrDraining)
			return
		}
		result, err := options.VerifyAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"), input)
		send(c, result, err)
	})
	group.POST("/agents/:id/unapprove", func(c *gin.Context) {
		var input struct {
			Version int64 `json:"version"`
		}
		if !validID(c.Param("id")) || decodeBody(c, &input) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		if options.UnapproveAgent == nil {
			send(c, nil, ErrDraining)
			return
		}
		err := options.UnapproveAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"), input.Version)
		send(c, nil, err)
	})
	for _, action := range []string{"rotate", "revoke"} {
		group.POST("/agents/:id/"+action, func(c *gin.Context) {
			var body struct {
				Version int64 `json:"version"`
			}
			if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
				send(c, nil, ErrInvalid)
				return
			}
			if action == "rotate" {
				material, e := s.RotateAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version)
				send(c, material, e)
			} else {
				send(c, nil, s.RevokeAgent(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version))
			}
		})
	}
	group.POST("/applications/:id/launch", func(c *gin.Context) {
		var body struct {
			Version int64 `json:"version"`
		}
		if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		if options.Capture == nil {
			send(c, nil, identity.ErrUnauthenticated)
			return
		}
		ref, e := options.Capture(c.Request.Context(), c.Request)
		if e != nil {
			send(c, nil, e)
			return
		}
		launch, e := s.Launch(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version, ref)
		send(c, launch, e)
	})
	group.POST("/applications/:id/probe", func(c *gin.Context) {
		var body struct{}
		if !validID(c.Param("id")) || decodeBody(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		app, e := s.ApplicationAccess(c.Request.Context(), c.Param("tenantID"), c.Param("id"), "probe")
		if e != nil {
			send(c, nil, e)
			return
		}
		if options.Probe == nil {
			send(c, nil, ErrDraining)
			return
		}
		probe, e := options.Probe(c.Request.Context(), app)
		send(c, probe, e)
	})
	return group.Routes()
}
