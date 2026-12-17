package tunnel

import (
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
)

func registerHealthRoutes(group *routecontract.Group, s *Service, options HTTPOptions) {
	group.GET("/applications/:id/health-profile", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		profile, err := s.HealthProfile(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, profile, err)
	})
	group.PATCH("/applications/:id/health-profile", func(c *gin.Context) {
		var input HealthProfileInput
		if !validID(c.Param("id")) || decodeBody(c, &input) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		profile, err := s.ConfigureHealth(c.Request.Context(), c.Param("tenantID"), c.Param("id"), input)
		send(c, profile, err)
	})
	group.GET("/applications/:id/health-schedule", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		schedule, err := s.HealthSchedule(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, schedule, err)
	})
	group.POST("/applications/:id/health-schedule", func(c *gin.Context) {
		var input HealthScheduleInput
		if !validID(c.Param("id")) || decodeBody(c, &input) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		schedule, err := s.SetHealthSchedule(c.Request.Context(), c.Param("tenantID"), c.Param("id"), input)
		send(c, schedule, err)
	})
	group.POST("/applications/:id/health-check", func(c *gin.Context) {
		var input HealthCheckInput
		if !validID(c.Param("id")) || decodeBody(c, &input) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		if options.HealthCheck == nil {
			send(c, nil, ErrDraining)
			return
		}
		result, err := options.HealthCheck(c.Request.Context(), c.Param("tenantID"), c.Param("id"), input)
		send(c, result, err)
	})
	group.GET("/applications/:id/health-history", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			send(c, nil, ErrInvalid)
			return
		}
		var window time.Duration
		switch c.DefaultQuery("window", "24h") {
		case "1h":
			window = time.Hour
		case "24h":
			window = 24 * time.Hour
		case "7d":
			window = healthRetention
		default:
			send(c, nil, ErrInvalid)
			return
		}
		limit, offset, err := pagination(c)
		if err != nil {
			send(c, nil, err)
			return
		}
		rows, err := s.HealthHistory(c.Request.Context(), c.Param("tenantID"), c.Param("id"), window, limit, offset)
		send(c, rows, err)
	})
}
