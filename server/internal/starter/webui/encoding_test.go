package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func staticEncodingRouter(t *testing.T) (*gin.Engine, []byte) {
	t.Helper()
	js := bytes.Repeat([]byte("const fixedBuildAsset = 'public immutable content';\n"), 4096)
	routes, err := Load(fstest.MapFS{
		"index.html":    {Data: []byte("<html>fixed shell</html>")},
		"assets/app.js": {Data: js}, "assets/app.css": {Data: bytes.Repeat([]byte(".fixed { color: blue; }\n"), 1024)},
		"assets/image.png": {Data: js}, "assets/font.woff2": {Data: js}, "public.txt": {Data: js},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	Register(r, routes)
	r.GET("/api/private", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"token": "dynamic-secret"}) })
	return r, js
}

func TestStaticEncodingNegotiationAndExactBytes(t *testing.T) {
	r, js := staticEncodingRouter(t)
	for _, tc := range []struct {
		name     string
		headers  []string
		encoding string
		status   int
	}{
		{"absent", nil, "", 200}, {"empty", []string{""}, "", 200},
		{"gzip", []string{"gzip"}, "gzip", 200}, {"case", []string{"GZip; q=1.000"}, "gzip", 200},
		{"browser", []string{"br, gzip;q=0.8"}, "gzip", 200},
		{"excluded", []string{"gzip;q=0"}, "", 200},
		{"explicit-beats-wildcard", []string{"gzip;q=0, *;q=1"}, "", 200},
		{"prefer-identity", []string{"gzip;q=0.2, identity;q=0.8"}, "", 200},
		{"identity-excluded", []string{"identity;q=0, gzip;q=0.1"}, "gzip", 200},
		{"wildcard", []string{"identity;q=0, *;q=0.5"}, "gzip", 200},
		{"none", []string{"gzip;q=0, identity;q=0"}, "", 406},
		{"wildcard-excluded", []string{"*;q=0"}, "", 406},
		{"unavailable", []string{"br"}, "", 200},
		{"invalid-quality", []string{"gzip;q=1.1"}, "", 200},
		{"nonfinite-quality", []string{"gzip;q=NaN"}, "", 200},
		{"quality-precision", []string{"gzip;q=0.1234"}, "", 200},
		{"unknown-parameter", []string{"gzip;level=1"}, "", 200},
		{"duplicate-exclusion", []string{"gzip;q=1, gzip;q=0"}, "", 200},
		{"multiple-lines", []string{"gzip;q=1", "gzip;q=0"}, "", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := httptest.NewRequest("GET", "/assets/app.js", nil)
			for _, v := range tc.headers {
				q.Header.Add("Accept-Encoding", v)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, q)
			if w.Code != tc.status || w.Header().Get("Content-Encoding") != tc.encoding {
				t.Fatalf("status=%d encoding=%q; want %d %q", w.Code, w.Header().Get("Content-Encoding"), tc.status, tc.encoding)
			}
			if !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatal("missing representation cache key")
			}
			if tc.status != 200 {
				return
			}
			if w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
				t.Fatal("wrong representation length")
			}
			body := w.Body.Bytes()
			if tc.encoding == "gzip" {
				if len(body) >= len(js)/2 {
					t.Fatal("fixed asset did not shrink")
				}
				z, err := gzip.NewReader(bytes.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				body, err = io.ReadAll(z)
				if err != nil {
					t.Fatal(err)
				}
				if err = z.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(body, js) {
				t.Fatal("asset bytes changed")
			}
			if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "no-cache" {
				t.Fatal("static security contract changed")
			}
		})
	}
}

func TestStaticEncodingHeadAndScope(t *testing.T) {
	r, _ := staticEncodingRouter(t)
	for _, asset := range []string{"/assets/app.js", "/assets/app.css"} {
		for _, accept := range []string{"gzip", "identity"} {
			responses := []*httptest.ResponseRecorder{}
			for _, method := range []string{"GET", "HEAD"} {
				q := httptest.NewRequest(method, asset, nil)
				q.Header.Set("Accept-Encoding", accept)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, q)
				responses = append(responses, w)
			}
			get, head := responses[0], responses[1]
			if get.Code != 200 || head.Code != 200 || head.Body.Len() != 0 {
				t.Fatal("HEAD returned a body or failed")
			}
			for _, k := range []string{"Content-Encoding", "Content-Length", "Content-Type", "Vary", "Content-Security-Policy", "Cache-Control"} {
				if get.Header().Get(k) != head.Header().Get(k) {
					t.Fatalf("HEAD %s differs", k)
				}
			}
		}
	}
	for _, asset := range []string{"/", "/index.html", "/assets/image.png", "/assets/font.woff2", "/public.txt", "/api/private", "/unknown", "/assets/app.js.gz"} {
		q := httptest.NewRequest("GET", asset, nil)
		q.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("compressed out-of-scope path %s", asset)
		}
		if strings.HasSuffix(asset, ".gz") || asset == "/unknown" {
			if w.Code != 404 {
				t.Fatal("static enumeration escaped")
			}
		}
		if asset == "/" && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("HTML cache contract changed")
		}
	}
	var bodies [][]byte
	for _, suffix := range []string{"", "?state=request-canary"} {
		q := httptest.NewRequest("GET", "/assets/app.js"+suffix, nil)
		q.Header.Set("Accept-Encoding", "gzip")
		q.Header.Set("Cookie", "session=request-canary")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		bodies = append(bodies, w.Body.Bytes())
	}
	if !bytes.Equal(bodies[0], bodies[1]) {
		t.Fatal("request data affected fixed compressed representation")
	}
}
