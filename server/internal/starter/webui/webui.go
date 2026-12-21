// Package webui serves only enumerated, trusted build assets. No path fallback exists.
package webui

import (
	"embed"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpencoding"
	"github.com/gin-gonic/gin"
)

//go:embed assets/*
var embedded embed.FS

func Routes() (map[string][]byte, error) { root, _ := fs.Sub(embedded, "assets"); return Load(root) }
func Load(root fs.FS) (map[string][]byte, error) {
	result := map[string][]byte{}
	err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, ".") || strings.ContainsAny(part, ":*?#\\") {
				return fmt.Errorf("unsafe frontend asset name")
			}
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(path.Ext(name))
		if name != "index.html" && ext != ".js" && ext != ".css" && ext != ".png" && ext != ".ico" && ext != ".svg" && ext != ".woff" && ext != ".woff2" && ext != ".ttf" && ext != ".jpg" && ext != ".webp" && ext != ".txt" {
			return fmt.Errorf("unapproved frontend asset type")
		}
		first := strings.Split(name, "/")[0]
		if first == "api" || first == "readyz" || first == "metrics" {
			return fmt.Errorf("reserved frontend asset path")
		}
		if name == "README.txt" {
			return nil
		}
		data, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		result["/"+name] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(result["/index.html"]) == 0 {
		return nil, fmt.Errorf("frontend not embedded; use release build script")
	}
	result["/"] = result["/index.html"]
	return result, nil
}
func Register(e *gin.Engine, routes map[string][]byte) {
	for name, data := range routes {
		var compressed []byte
		ext := strings.ToLower(path.Ext(name))
		if ext == ".js" || ext == ".css" {
			compressed = httpencoding.Gzip(data)
		}
		handler := func(c *gin.Context) {
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Referrer-Policy", "no-referrer")
			c.Header("X-Frame-Options", "DENY")
			c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
			c.Header("Cache-Control", "no-cache")
			if name == "/" || name == "/index.html" {
				c.Header("Cache-Control", "no-store")
			}
			typ := mime.TypeByExtension(path.Ext(name))
			if name == "/" {
				typ = "text/html; charset=utf-8"
			}
			if typ == "" {
				typ = "application/octet-stream"
			}
			body := data
			if ext == ".js" || ext == ".css" {
				c.Writer.Header().Add("Vary", "Accept-Encoding")
				encoded, acceptable := httpencoding.SelectGzip(c.Request.Header, compressed != nil)
				if !acceptable {
					c.Status(http.StatusNotAcceptable)
					return
				}
				if encoded {
					c.Header("Content-Encoding", "gzip")
					body = compressed
				}
			}
			c.Header("Content-Type", typ)
			c.Header("Content-Length", strconv.Itoa(len(body)))
			if c.Request.Method == http.MethodHead {
				c.Status(http.StatusOK)
				return
			}
			c.Data(http.StatusOK, typ, body)
		}
		e.GET(name, handler)
		e.HEAD(name, handler)
	}
}
