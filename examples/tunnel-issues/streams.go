package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/websocket"
)

// One anonymous file per deployment. A reader owns a lease on the old file
// while a replacement uploads. Neither network operation holds the app lock.
type attachment struct {
	file    *os.File
	size    int64
	digest  string
	readers int
	retired bool
}

func (a *app) release(f *attachment) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f.readers--
	if f.retired && f.readers == 0 {
		f.file.Close()
	}
}
func (a *app) upload(w http.ResponseWriter, r *http.Request, id string, s session) {
	if r.Header.Get("Origin") != a.origin || !s.writer || !equal(s.csrf, r.Header.Get("X-Issues-CSRF")) {
		w.WriteHeader(403)
		return
	}
	if !a.uploading.CompareAndSwap(false, true) {
		w.WriteHeader(409)
		return
	}
	defer a.uploading.Store(false)
	file, err := os.CreateTemp("", "issues-")
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if os.Remove(file.Name()) != nil {
		file.Close()
		w.WriteHeader(503)
		return
	}
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, h), http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil || size == 0 {
		file.Close()
		w.WriteHeader(400)
		return
	}
	next := &attachment{file: file, size: size, digest: fmt.Sprintf("%x", h.Sum(nil))}
	a.mu.Lock()
	if a.sessions[id] != s || !time.Now().Before(s.expires) || r.Context().Err() != nil {
		a.mu.Unlock()
		file.Close()
		w.WriteHeader(403)
		return
	}
	old := a.file
	a.file = next
	if old != nil {
		old.retired = true
		if old.readers == 0 {
			old.file.Close()
		}
	}
	a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"deployment": a.caption, "bytes": size, "sha256": next.digest})
}
func (a *app) download(w http.ResponseWriter) {
	a.mu.Lock()
	f := a.file
	if f != nil {
		f.readers++
	}
	a.mu.Unlock()
	if f == nil {
		w.WriteHeader(404)
		return
	}
	defer a.release(f)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="issues.bin"`)
	w.Header().Set("X-Issues-SHA256", f.digest)
	_, _ = io.Copy(w, io.NewSectionReader(f.file, 0, f.size))
}
func (a *app) stream(w http.ResponseWriter, r *http.Request, id string, s session) {
	active := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.sessions[id] == s && time.Now().Before(s.expires)
	}
	if r.URL.Path == "/ws" {
		up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == a.origin }}
		c, err := up.Upgrade(w, r, http.Header{"X-Issues-Build": {a.build}, "X-Issues-Tenant": {a.tenant}, "X-Issues-Authentication": {a.authenticationMode()}})
		if err != nil {
			return
		}
		defer c.Close()
		c.SetReadLimit(256)
		for active() {
			_ = c.SetReadDeadline(s.expires)
			kind, data, err := c.ReadMessage()
			if err != nil || kind != websocket.TextMessage || !active() {
				return
			}
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if c.WriteMessage(kind, append([]byte(a.caption+" · "), data...)) != nil {
				return
			}
		}
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for active() {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", a.caption); err != nil {
			return
		}
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		select {
		case <-ticker.C:
		case <-r.Context().Done():
			return
		}
	}
}
