package runtimehttp

import (
	"context"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/requestmeta"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCorrelationMetricsAndRedaction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	core, logs := observer.New(zap.InfoLevel)
	o, e := New(strings.Repeat("s", 40), zap.New(core), nil)
	if e != nil {
		t.Fatal(e)
	}
	r := gin.New()
	r.Use(o.Middleware())
	r.GET("/objects/:id", func(c *gin.Context) { ids := requestmeta.From(c.Request.Context()); c.String(200, ids.TraceID) })
	o.Register(r, func(context.Context) error { return fmt.Errorf("db password=hidden") })
	call := func(path, token, trace string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Request-ID", "forged")
		req.Header.Set("X-Starter-Observe-Token", token)
		req.Header.Set("traceparent", trace)
		r.ServeHTTP(w, req)
		return w
	}
	trace := "00-12345678901234567890123456789012-1234567890123456-01"
	w := call("/objects/customer-secret?code=secret-code", "", trace)
	if w.Code != 200 || w.Body.String() != "12345678901234567890123456789012" || w.Header().Get("X-Request-ID") == "forged" || w.Header().Get("traceparent") == trace {
		t.Fatal(w)
	}
	bad := call("/objects/second-secret", "", "00-00000000000000000000000000000000-1234567890123456-01")
	if bad.Body.String() == strings.Repeat("0", 32) {
		t.Fatal("accepted zero trace")
	}
	for i := 0; i < 50; i++ {
		call(fmt.Sprintf("/arbitrary-secret-%d", i), "", "")
	}
	if call("/metrics", "", "").Code != 401 {
		t.Fatal("unprotected metrics")
	}
	metrics := call("/metrics", strings.Repeat("s", 40), "")
	if metrics.Code != 200 || !strings.Contains(metrics.Body.String(), `route="/objects/:id"`) || !strings.Contains(metrics.Body.String(), `route="unmatched"`) {
		t.Fatal(metrics.Body.String())
	}
	ready := call("/readyz", "", "")
	if ready.Code != 503 || strings.Contains(ready.Body.String(), "hidden") {
		t.Fatal(ready)
	}
	for _, s := range []string{fmt.Sprint(logs.All()), metrics.Body.String()} {
		for _, forbidden := range []string{"customer-secret", "secret-code", "second-secret", "arbitrary-secret", "hidden", strings.Repeat("s", 40)} {
			if strings.Contains(s, forbidden) {
				t.Fatalf("telemetry leaked %s", forbidden)
			}
		}
	}
	if len(o.values) > 6 {
		t.Fatalf("unbounded route labels: %d", len(o.values))
	}
}
