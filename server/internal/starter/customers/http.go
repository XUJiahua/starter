package customers

import (
	"encoding/json"
	"errors"
	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/listquery"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"

	"unicode/utf8"
)

func Register(group *gin.RouterGroup, s *Service) {
	routes := group.Group("/tenants/:tenantID/customers")
	routes.GET("", func(c *gin.Context) {
		query, e := listquery.Parse(c.Request.URL.RawQuery, querySpec)
		if e != nil {
			send(c, nil, ErrInvalid)
			return
		}
		rows, meta, e := s.Query(c.Request.Context(), c.Param("tenantID"), query)
		if e != nil {
			send(c, nil, e)
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": rows, "msg": "success", "meta": meta})
	})
	routes.GET("/:id", func(c *gin.Context) {
		row, e := s.Get(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, row, e)
	})
	routes.POST("", func(c *gin.Context) {
		var body struct {
			Name  string `json:"name"`
			Phone string `json:"phone"`
		}
		if decode(c, &body, "name", "phone") != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.Create(c.Request.Context(), c.Param("tenantID"), body.Name, body.Phone)
		send(c, row, e)
	})
	routes.PATCH("/:id", func(c *gin.Context) {
		var body struct {
			Name    string `json:"name"`
			Phone   string `json:"phone"`
			Version int64  `json:"version"`
		}
		if decode(c, &body, "name", "phone", "version") != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.Update(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Name, body.Phone, body.Version)
		send(c, row, e)
	})
	routes.DELETE("/:id", func(c *gin.Context) {
		var body struct {
			Version int64 `json:"version"`
		}
		if decode(c, &body, "version") != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.Delete(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version)
		send(c, row, e)
	})
}
func decode(c *gin.Context, out any, allowed ...string) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	raw, e := io.ReadAll(c.Request.Body)
	if e != nil {
		return e
	}
	if !utf8.Valid(raw) {
		return ErrInvalid
	}
	if e = httpinput.Decode(raw, out); e != nil {
		return e
	}
	var fields map[string]json.RawMessage
	if e = json.Unmarshal(raw, &fields); e != nil {
		return e
	}
	for key := range fields {
		ok := false
		for _, a := range allowed {
			if key == a {
				ok = true
				break
			}
		}
		if !ok {
			return ErrInvalid
		}
	}
	return nil
}
func send(c *gin.Context, data any, e error) {
	if e == nil {
		c.JSON(200, gin.H{"code": 0, "data": data, "msg": "success"})
		return
	}
	status, message := 500, "internal server error"
	switch {
	case errors.Is(e, authz.ErrUnavailable):
		status = http.StatusServiceUnavailable
		message = "authorization unavailable"
	case errors.Is(e, identity.ErrUnauthenticated):
		status = 401
		message = e.Error()
	case errors.Is(e, ErrForbidden):
		status = 403
		message = e.Error()
	case errors.Is(e, ErrNotFound):
		status = 404
		message = e.Error()
	case errors.Is(e, ErrInvalid):
		status = 400
		message = e.Error()
	case errors.Is(e, ErrConflict):
		status = 409
		message = e.Error()
	default:
		_ = c.Error(e)
	}
	keys := map[int]string{400: "invalid_request", 401: "unauthenticated", 403: "forbidden", 404: "not_found", 409: "conflict", 500: "internal", 503: "unavailable"}
	detail := gin.H{"key": keys[status]}
	var field *FieldError
	if errors.As(e, &field) {
		detail["key"] = "invalid_field"
		detail["field"] = field.Field
	}
	c.JSON(status, gin.H{"code": status, "data": nil, "msg": message, "error": detail})
}
