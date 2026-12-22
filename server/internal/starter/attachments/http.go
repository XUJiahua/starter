package attachments

import (
	"bytes"
	"errors"
	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/listquery"
	"github.com/gin-gonic/gin"
	"io"
	"mime"
	"net/http"
)

// Register expects the authenticated Starter group with explicit-header or
// Origin-verified-session write protection. Service methods also enforce identity.
func Register(group *gin.RouterGroup, s *Service) {
	routes := group.Group("/tenants/:tenantID/attachments")
	routes.GET("", func(c *gin.Context) {
		query, err := listquery.Parse(c.Request.URL.RawQuery, querySpec)
		if err != nil {
			send(c, nil, ErrInvalid)
			return
		}
		rows, meta, err := s.Query(c.Request.Context(), c.Param("tenantID"), query)
		if err != nil {
			send(c, nil, err)
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": rows, "msg": "success", "meta": meta})
	})
	routes.GET("/:id", func(c *gin.Context) {
		row, e := s.Get(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		send(c, row, e)
	})
	routes.GET("/:id/content", func(c *gin.Context) {
		row, data, e := s.Download(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		if e != nil {
			send(c, nil, e)
			return
		}
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.Name}))
		c.Header("Content-Type", "application/octet-stream")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "private, no-store")
		c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
		// Authorization precedes all HTTP range/conditional handling on every request.
		http.ServeContent(c.Writer, c.Request, row.Name, row.UpdatedAt, bytes.NewReader(data))
	})
	// Inline preview only for allowlisted raster images and PDF, decided from the stored bytes.
	// Every other type (including SVG and HTML) is refused here and stays download-only.
	routes.GET("/:id/preview", func(c *gin.Context) {
		row, data, e := s.Download(c.Request.Context(), c.Param("tenantID"), c.Param("id"))
		if e != nil {
			send(c, nil, e)
			return
		}
		kind, ok := PreviewType(data)
		if !ok {
			send(c, nil, ErrInvalid)
			return
		}
		c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": row.Name}))
		c.Header("Content-Type", kind)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "private, no-store")
		c.Header("Cross-Origin-Resource-Policy", "same-origin")
		// Defense in depth for direct navigation; the app itself renders previews from blob URLs.
		// PDF viewers need object rendering; scripts stay blocked for every preview.
		if kind == "application/pdf" {
			c.Header("Content-Security-Policy", "sandbox; default-src 'none'; object-src 'self'")
		} else {
			c.Header("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'")
		}
		http.ServeContent(c.Writer, c.Request, row.Name, row.UpdatedAt, bytes.NewReader(data))
	})
	routes.POST("", func(c *gin.Context) {
		if e := s.CanUpload(c.Request.Context(), c.Param("tenantID")); e != nil {
			send(c, nil, e)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxBytes+32768)
		reader, e := c.Request.MultipartReader()
		if e != nil {
			send(c, nil, ErrInvalid)
			return
		}
		part, e := reader.NextPart()
		if e != nil {
			send(c, nil, ErrInvalid)
			return
		}
		defer part.Close()
		_, params, e := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if e != nil || part.FormName() != "file" || !ValidName(params["filename"]) {
			send(c, nil, ErrInvalid)
			return
		}
		data, e := io.ReadAll(io.LimitReader(part, MaxBytes+1))
		if e != nil {
			send(c, nil, ErrInvalid)
			return
		}
		if len(data) > MaxBytes {
			send(c, nil, ErrTooLarge)
			return
		}
		if _, e = reader.NextPart(); e != io.EOF {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.Upload(c.Request.Context(), c.Param("tenantID"), params["filename"], data)
		send(c, row, e)
	})
	routes.PATCH("/:id", func(c *gin.Context) {
		var body struct {
			Name    string `json:"name"`
			Version int64  `json:"version"`
		}
		if decode(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.Rename(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Name, body.Version)
		send(c, row, e)
	})
	routes.DELETE("/:id", func(c *gin.Context) {
		var body struct {
			Version int64 `json:"version"`
		}
		if decode(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		row, e := s.Delete(c.Request.Context(), c.Param("tenantID"), c.Param("id"), body.Version)
		send(c, row, e)
	})
}
func decode(c *gin.Context, out interface{}) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	data, e := io.ReadAll(c.Request.Body)
	if e != nil {
		return e
	}
	return httpinput.Decode(data, out)
}
func send(c *gin.Context, data interface{}, e error) {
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
	case errors.Is(e, ErrTooLarge):
		status = 413
		message = e.Error()
	case errors.Is(e, ErrConflict):
		status = 409
		message = e.Error()
	default:
		_ = c.Error(e)
	}
	keys := map[int]string{400: "invalid_request", 401: "unauthenticated", 403: "forbidden", 404: "not_found", 409: "conflict", 413: "invalid_request", 500: "internal", 503: "unavailable"}
	detail := gin.H{"key": keys[status]}
	c.JSON(status, gin.H{"code": status, "data": nil, "msg": message, "error": detail})
}
