package workorders

import (
	"errors"
	"io"
	"net/http"

	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
)

// WorkspaceRoutes extends the fixed generated CRUD surface at installation.
// Both commands inherit the same authenticated group and Origin checks.
func WorkspaceRoutes(s *Service) []routecontract.Route {
	group := routecontract.New()
	batch := group.Group("/tenants/:tenantID/workorders/batch")
	batch.POST("/preview", func(c *gin.Context) {
		var body struct {
			Items []Revision `json:"items"`
		}
		if decodeBatch(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		rows, err := s.PreviewStatus(c.Request.Context(), c.Param("tenantID"), body.Items)
		send(c, rows, err)
	})
	batch.POST("/status", func(c *gin.Context) {
		var body struct {
			Items  []Revision `json:"items"`
			Status string     `json:"status"`
		}
		if decodeBatch(c, &body) != nil {
			send(c, nil, ErrInvalid)
			return
		}
		progress, err := s.ChangeStatus(c.Request.Context(), c.Param("tenantID"), body.Items, body.Status)
		if err == nil || errors.Is(err, ErrInvalid) {
			send(c, progress, err)
			return
		}
		sendStopped(c, progress, err)
	})
	return append(Routes(s), group.Routes()...)
}

func decodeBatch(c *gin.Context, body any) error {
	if c.Request.URL.RawQuery != "" || c.Request.URL.ForceQuery {
		return ErrInvalid
	}
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if err != nil {
		return err
	}
	return httpinput.DecodeFields(data, body, "items", "status", "id", "version")
}

// Progress is anonymous and outside data. Never echo IDs, titles or raw
// database errors after a permission, identity or commit failure.
func sendStopped(c *gin.Context, progress Progress, err error) {
	status, key := http.StatusInternalServerError, "internal"
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		status, key = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, ErrForbidden):
		status, key = http.StatusForbidden, "forbidden"
	case errors.Is(err, ErrNotFound):
		status, key = http.StatusNotFound, "not_found"
	case errors.Is(err, ErrConflict):
		status, key = http.StatusConflict, "conflict"
	case errors.Is(err, authz.ErrUnavailable):
		status, key = http.StatusServiceUnavailable, "unavailable"
	default:
		_ = c.Error(err)
	}
	c.JSON(status, gin.H{"code": status, "data": nil, "msg": http.StatusText(status), "error": gin.H{"key": key}, "progress": progress})
}
