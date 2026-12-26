package tunnel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Only the process-local DNS mapping and identity adapter are fixtures.
// The browser talks HTTPS to the actual host router, gateway, WSS Agent
// and two distinct upstream listeners. Pin just this disposable certificate.
func TestWildcardBrowser(t *testing.T) {
	if os.Getenv("STARTER_WILDCARD_BROWSER") != "1" {
		t.Skip("dedicated Chromium journey")
	}
	upstream := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.Header.Get("Cookie"), "__Host-starter_gateway") {
				t.Error("gateway session forwarded to target")
			}
			if name == "B" {
				if _, err := r.Cookie("x"); err == nil {
					t.Error("sibling received host-only cookie")
				}
			}
			switch r.URL.Path {
			case "/":
				if name == "A" {
					w.Header().Add("Set-Cookie", "x=1; Path=/; Domain="+fixtureDomain+"; Secure; HttpOnly; SameSite=Lax")
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				io.WriteString(w, "<!doctype html><title>"+name+"</title>")
			case "/cookies":
				io.WriteString(w, r.Header.Get("Cookie"))
			case "/events":
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: "+name+"\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
			case "/socket":
				upgrade := websocket.Upgrader{}
				socket, err := upgrade.Upgrade(w, r, nil)
				if err != nil {
					t.Errorf("websocket upgrade: %v", err)
					return
				}
				defer socket.Close()
				_ = socket.SetReadDeadline(time.Now().Add(5 * time.Second))
				_, payload, err := socket.ReadMessage()
				if err == nil {
					err = socket.WriteMessage(websocket.TextMessage, append([]byte(name+":"), payload...))
				}
				if err != nil {
					t.Error(err)
				}
			default:
				http.NotFound(w, r)
			}
		}
	}
	a := newAgentRuntimeCatalog(t, upstream("A"), testConnectionHello().Info, true, nil, func(o *ModuleOptions) { o.Suffix = fixtureDomain; o.CatalogHosts = nil })
	other := httptest.NewServer(upstream("B"))
	t.Cleanup(other.Close)
	_, port, err := net.SplitHostPort(other.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Rules[0].Ports = append(a.cfg.Rules[0].Ports, n)
	b, err := a.f.s.CreateApplication(a.f.alice, "alpha", a.site.ID, ApplicationInput{Slug: "other", Title: "Second app", Enabled: true, ParentVersion: a.site.Version, TargetURL: other.URL})
	if err != nil {
		t.Fatal(err)
	}
	a.start(t)
	verified, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || verified.State != "admitted" {
		t.Fatalf("agent verification: %s %v", verified.State, err)
	}
	urls := []string{}
	for _, app := range []Application{a.app, b} {
		launch, err := a.f.s.Launch(a.f.alice, "alpha", app.ID, app.Version, fixtureReference())
		if err != nil {
			t.Fatal(err)
		}
		urls = append(urls, launch.EntryURL)
	}
	cert, _, _ := controlCertificate(t)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pin := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	data, err := json.Marshal(map[string]any{"urls": urls, "suffix": fixtureDomain, "address": a.control.Listener.Addr().String(), "pin": base64.StdEncoding.EncodeToString(pin[:])})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	browser := exec.CommandContext(ctx, "node", "tests/tunnel/wildcard-journey.mjs")
	browser.Dir = "../../../../web"
	browser.Stdin = bytes.NewReader(data)
	browser.Stderr = os.Stderr
	if err = browser.Run(); err != nil {
		t.Fatal("wildcard browser journey", err)
	}
}
