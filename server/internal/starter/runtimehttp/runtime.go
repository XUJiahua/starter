// Package runtimehttp supplies bounded, credential-free production telemetry.
package runtimehttp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/dbmetrics"
	"github.com/XUJiahua/starter/server/internal/starter/requestmeta"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type sample struct {
	Count   uint64
	Seconds float64
	Buckets [6]uint64
}
type key struct {
	Method, Route string
	Status        int
}
type Observer struct {
	database *dbmetrics.Metrics
	mu       sync.Mutex
	values   map[key]sample
	token    string
	log      *zap.Logger
}

var bounds = [...]float64{.01, .05, .1, .5, 1, 5}
var parent = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)

func New(token string, log *zap.Logger, database *dbmetrics.Metrics) (*Observer, error) {
	if len(token) < 32 || len(token) > 256 || strings.TrimSpace(token) != token {
		return nil, fmt.Errorf("observe token must contain 32..256 bytes without surrounding whitespace")
	}
	return &Observer{database: database, values: map[key]sample{}, token: token, log: log}, nil
}
func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("correlation entropy unavailable")
	}
	return hex.EncodeToString(b)
}

// Correlation issues server-side request/trace/span IDs for every request, so audit
// events always carry them even when Operations telemetry is disabled. A client
// X-Request-ID is never trusted; only a well-formed traceparent trace ID is adopted.
func Correlation() gin.HandlerFunc {
	return func(c *gin.Context) {
		correlate(c)
		c.Next()
	}
}
func correlate(c *gin.Context) requestmeta.IDs {
	if ids := requestmeta.From(c.Request.Context()); ids.RequestID != "" {
		return ids
	}
	ids := requestmeta.IDs{RequestID: uuid.NewString(), TraceID: randomID(16), SpanID: randomID(8)}
	flags := "01"
	if m := parent.FindStringSubmatch(c.GetHeader("traceparent")); m != nil && m[1] != strings.Repeat("0", 32) && m[2] != strings.Repeat("0", 16) {
		ids.TraceID = m[1]
		flags = m[3]
	}
	c.Request = c.Request.WithContext(requestmeta.With(c.Request.Context(), ids))
	c.Header("X-Request-ID", ids.RequestID)
	c.Header("traceparent", "00-"+ids.TraceID+"-"+ids.SpanID+"-"+flags)
	return ids
}

func (o *Observer) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := correlate(c)
		ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		start := time.Now()
		c.Next()
		elapsed := time.Since(start).Seconds()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		method := c.Request.Method
		switch method {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		default:
			method = "OTHER"
		}
		k := key{method, route, c.Writer.Status()}
		o.mu.Lock()
		s := o.values[k]
		s.Count++
		s.Seconds += elapsed
		for i, b := range bounds {
			if elapsed <= b {
				s.Buckets[i]++
			}
		}
		o.values[k] = s
		o.mu.Unlock()
		o.log.Info("http_request", zap.String("method", method), zap.String("route", route), zap.Int("status", k.Status), zap.Float64("duration_seconds", elapsed), zap.String("request_id", ids.RequestID), zap.String("trace_id", ids.TraceID), zap.String("span_id", ids.SpanID))
	}
}
func (o *Observer) Register(e *gin.Engine, check func(context.Context) error) {
	e.GET("/readyz", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if check(ctx) != nil {
			c.JSON(503, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(200, gin.H{"status": "ready"})
	})
	e.GET("/metrics", func(c *gin.Context) {
		if subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Starter-Observe-Token")), []byte(o.token)) != 1 {
			c.AbortWithStatus(401)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		o.mu.Lock()
		snapshot := make(map[key]sample, len(o.values))
		for k, v := range o.values {
			snapshot[k] = v
		}
		o.mu.Unlock()
		keys := make([]key, 0, len(snapshot))
		for k := range snapshot {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
		o.writeDatabase(c.Writer)
		fmt.Fprintf(c.Writer, "# TYPE starter_go_goroutines gauge\nstarter_go_goroutines %d\n", runtime.NumGoroutine())
		fmt.Fprintln(c.Writer, "# TYPE starter_http_requests_total counter\n# TYPE starter_http_duration_seconds histogram")
		for _, k := range keys {
			s := snapshot[k]
			labels := fmt.Sprintf("method=%q,route=%q,status=%q", k.Method, k.Route, fmt.Sprint(k.Status))
			fmt.Fprintf(c.Writer, "starter_http_requests_total{%s} %d\n", labels, s.Count)
			for i, b := range bounds {
				fmt.Fprintf(c.Writer, "starter_http_duration_seconds_bucket{%s,le=%q} %d\n", labels, fmt.Sprint(b), s.Buckets[i])
			}
			fmt.Fprintf(c.Writer, "starter_http_duration_seconds_bucket{%s,le=\"+Inf\"} %d\nstarter_http_duration_seconds_count{%s} %d\nstarter_http_duration_seconds_sum{%s} %g\n", labels, s.Count, labels, s.Count, labels, s.Seconds)
		}
	})
}
