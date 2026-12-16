// Command tunnel-issues is a disposable local business application. Its
// credentials are independent of the control plane and never grant tunnel access.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type session struct {
	csrf    string
	writer  bool
	expires time.Time
}
type issue struct {
	ID, Version int
	Title       string
	Done        bool
}
type app struct {
	mu                              sync.Mutex
	caption, origin, writer, reader string
	sessions                        map[string]session
	issues                          []issue
	next                            int
}
type links struct{ Context, Deployment string }

func (l links) URL(path string) string {
	return path + "?" + url.Values{"ctx": {l.Context}, "deployment": {l.Deployment}}.Encode()
}

type view struct {
	links
	Caption, CSRF    string
	SignedIn, Writer bool
	Issues           []issue
}

func token() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func cookie(w http.ResponseWriter, name, value string) {
	age := 300
	if value == "" {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}
func value(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}
func equal(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	if "https://"+r.Host != a.origin {
		w.WriteHeader(421)
		return
	}
	if r.Method == "HEAD" && r.URL.Path == "/" {
		w.WriteHeader(200)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	l := links{q.Get("ctx"), q.Get("deployment")}
	if err != nil || len(q["ctx"]) != 1 || len(q["deployment"]) != 1 || l.Context == "" || l.Deployment == "" {
		w.WriteHeader(400)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.Header.Get("Origin") != a.origin || r.ParseForm() != nil {
			w.WriteHeader(403)
			return
		}
	}
	a.mu.Lock()
	now := time.Now()
	for key, s := range a.sessions {
		if !now.Before(s.expires) {
			delete(a.sessions, key)
		}
	}
	id := value(r, "issues_session")
	s, ok := a.sessions[id]
	ok = ok && equal(s.csrf, value(r, "issues_csrf"))
	if r.Method == "GET" && r.URL.Path == "/" {
		v := view{links: l, Caption: a.caption, SignedIn: ok}
		if ok {
			v.CSRF = s.csrf
			v.Writer = s.writer
			v.Issues = append([]issue(nil), a.issues...)
		} else {
			v.CSRF = token()
			cookie(w, "issues_pre", v.CSRF)
		}
		a.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, v)
		return
	}
	defer a.mu.Unlock()
	if r.Method != "POST" {
		w.WriteHeader(404)
		return
	}
	f := r.PostForm
	if r.URL.Path == "/login" {
		writer := equal(a.writer, f.Get("password"))
		if ok || !equal(value(r, "issues_pre"), f.Get("csrf")) || (!writer && !equal(a.reader, f.Get("password"))) {
			w.WriteHeader(403)
			return
		}
		if len(a.sessions) >= 64 {
			w.WriteHeader(503)
			return
		}
		id = token()
		s = session{token(), writer, now.Add(5 * time.Minute)}
		a.sessions[id] = s
		cookie(w, "issues_pre", "")
		cookie(w, "issues_session", id)
		cookie(w, "issues_csrf", s.csrf)
	} else {
		if !ok || !equal(s.csrf, f.Get("csrf")) {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/logout" {
			delete(a.sessions, id)
			cookie(w, "issues_session", "")
			cookie(w, "issues_csrf", "")
			fmt.Fprint(w, "已退出 "+a.caption+"，请从控制台重新打开。")
			return
		}
		if !s.writer {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/issues":
			title := strings.TrimSpace(f.Get("title"))
			if title == "" || len(title) > 200 || len(a.issues) >= 100 {
				w.WriteHeader(400)
				return
			}
			a.next++
			a.issues = append(a.issues, issue{a.next, 1, title, false})
		case "/status", "/delete":
			n, _ := strconv.Atoi(f.Get("id"))
			version, _ := strconv.Atoi(f.Get("version"))
			found := false
			for i, row := range a.issues {
				if row.ID != n || row.Version != version {
					continue
				}
				if r.URL.Path == "/delete" {
					a.issues = append(a.issues[:i], a.issues[i+1:]...)
				} else {
					a.issues[i].Done = !row.Done
					a.issues[i].Version++
				}
				found = true
				break
			}
			if !found {
				w.WriteHeader(409)
				return
			}
		default:
			w.WriteHeader(404)
			return
		}
	}
	http.Redirect(w, r, l.URL("/"), http.StatusSeeOther)
}
func main() {
	a := &app{caption: os.Getenv("ISSUES_CAPTION"), origin: os.Getenv("ISSUES_ORIGIN"), writer: os.Getenv("ISSUES_WRITER"), reader: os.Getenv("ISSUES_READER"), sessions: map[string]session{}, next: 1}
	if a.caption == "" || a.origin == "" || len(a.writer) < 20 || len(a.reader) < 20 || a.writer == a.reader {
		os.Exit(2)
	}
	a.issues = []issue{{1, 1, a.caption + " · 核对接入", false}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	fmt.Println(ln.Addr())
	server := http.Server{Handler: a, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 65536}
	if server.Serve(ln) != nil {
		os.Exit(1)
	}
}

var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Caption}} · 事项</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#f5f7fa;color:#253247;font:16px/1.6 system-ui,sans-serif}main{max-width:760px;margin:6vh auto;padding:16px}header,article,form{display:flex;align-items:center;gap:12px;flex-wrap:wrap}header,article{justify-content:space-between}section{background:white;border:1px solid #e1e6ed;border-radius:12px;padding:20px;margin:20px 0}h1{font-size:24px;margin:0}h2{font-size:18px}button,input{border:1px solid #c5cfdb;border-radius:6px;padding:10px 14px;font:inherit;max-width:100%}button{cursor:pointer;background:white;color:#22589e}input{min-width:0;flex:1 1 160px}.primary{background:#185dc1;color:white;border-color:#185dc1}article{border-top:1px solid #e6eaf0;padding:16px 0;overflow-wrap:anywhere}small{color:#536375}button:focus-visible,input:focus-visible{outline:3px solid #2879d3;outline-offset:3px}
</style><main><header><h1>{{.Caption}} · 事项</h1>
{{if .SignedIn}}<form method="post" action="{{.URL "/logout"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>退出应用</button></form>{{end}}</header>
{{if .SignedIn}}
{{if .Writer}}<section><form method="post" action="{{.URL "/issues"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><input aria-label="事项名称" name="title" placeholder="要跟进什么？" required maxlength="60"><button class="primary">新增事项</button></form></section>{{else}}<p>只读访问</p>{{end}}
<section><h2>全部事项</h2>{{range .Issues}}<article><div><small>#{{.ID}} · {{if .Done}}已完成{{else}}待处理{{end}}</small><br><span>{{.Title}}</span></div>
{{if $.Writer}}<form method="post" action="{{$.URL "/status"}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="version" value="{{.Version}}"><button>{{if .Done}}重新打开{{else}}完成{{end}}</button><button formaction="{{$.URL "/delete"}}">删除</button></form>{{end}}</article>{{else}}<p>暂无事项</p>{{end}}</section>
{{else}}<section><h2>登录事项应用</h2><p>使用本部署的演示口令。请勿输入控制台密码。</p><form method="post" action="{{.URL "/login"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="password" name="password" aria-label="演示口令" autocomplete="current-password" required><button class="primary">登录</button></form></section>{{end}}</main></html>`))
