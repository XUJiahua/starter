// Command tunnel-issues is a disposable local business application. Its
// credentials are independent of the control plane and never grant tunnel access.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type session struct {
	csrf     string
	writer   bool
	expires  time.Time
	external *externalSession
}
type issue struct {
	ID, Version int
	Title       string
	Done        bool
}
type app struct {
	tenant                          string
	pending                         map[string]interaction
	build                           string
	file                            *attachment
	uploading                       atomic.Bool
	mu                              sync.Mutex
	caption, origin, writer, reader string
	sessions                        map[string]session
	issues                          []issue
	next                            int
	oidc                            *nativeOIDC
}
type links struct{ Context, Deployment string }

func (l links) URL(path string) string {
	return path + "?" + url.Values{"ctx": {l.Context}, "deployment": {l.Deployment}}.Encode()
}

type view struct {
	Tenant string
	links
	Caption, CSRF, Script string
	Problem               string
	SignedIn, Writer      bool
	OIDC                  bool
	Issues                []issue
}

// Render a fresh GET link for rejected native submissions. Never include
// submitted values or resend the failed write when returning to the list.
func (a *app) rejectForm(w http.ResponseWriter, l links, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = page.Execute(w, view{Tenant: a.tenant, Caption: a.caption, links: l, Problem: message})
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

// Only validate submitted fields here. Missing values still go through the
// existing CSRF, credential and business checks. Routing stays in the URL.
func validFormFields(path string, form url.Values) bool {
	var allowed []string
	switch path {
	case "/relay":
		allowed = []string{"csrf", "password"}
	case "/issues":
		allowed = []string{"csrf", "title"}
	case "/status", "/delete":
		allowed = []string{"csrf", "id", "version"}
	case "/logout":
		allowed = []string{"csrf"}
	default:
		return false
	}
	for name, values := range form {
		if len(values) != 1 || !slices.Contains(allowed, name) {
			return false
		}
	}
	return true
}

// The immutable operator configuration selects the mode for both HTTP and
// hijacked WebSocket responses. It never comes from a browser header.
func (a *app) authenticationMode() string {
	if a.oidc != nil {
		return "native-oidc"
	}
	return "local"
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Issues-Build", a.build)
	w.Header().Set("X-Issues-Tenant", a.tenant)
	w.Header().Set("X-Issues-Authentication", a.authenticationMode())
	formAction := "'self'"
	if a.oidc != nil {
		// Startup has already validated this exact HTTPS issuer. Native form
		// redirects may reach only its origin, never a request-selected IdP.
		issuer, _ := url.Parse(a.oidc.config.Issuer)
		formAction += " " + issuer.Scheme + "://" + issuer.Host
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; worker-src 'none'; connect-src 'self' "+"wss://"+r.Host+"; style-src 'unsafe-inline'; form-action "+formAction+"; base-uri 'none'; frame-ancestors 'none'")
	if "https://"+r.Host != a.origin || len(r.Cookies()) != len(r.CookiesNamed("issues_flow"))+len(r.CookiesNamed("issues_pre"))+len(r.CookiesNamed("issues_session"))+len(r.CookiesNamed("issues_csrf")) {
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
	if a.oidc != nil {
		for _, name := range []string{"issues_pre", "issues_flow", "issues_session", "issues_csrf"} {
			if len(r.CookiesNamed(name)) > 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
	}
	if r.Method == "POST" && r.URL.Path != "/upload" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.Header.Get("Origin") != a.origin || r.ParseForm() != nil {
			w.WriteHeader(403)
			return
		}
		if !validFormFields(r.URL.Path, r.PostForm) {
			a.rejectForm(w, l, http.StatusBadRequest, "表单字段无效或重复，请返回后重新填写。")
			return
		}
	}
	if a.oidc != nil {
		if r.Method == "POST" && r.URL.Path == "/relay" {
			a.oidc.begin(a, w, r, l)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/oidc/callback" {
			a.oidc.callback(a, w, r, l)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/" {
			a.oidc.cancel(r, l)
		}
		if !a.oidc.live(a, w, r) {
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
	if r.Method == "GET" && r.URL.Path == "/callback" {
		if ok {
			a.mu.Unlock()
			w.WriteHeader(http.StatusForbidden)
			return
		}
		defer a.mu.Unlock()
		a.callback(w, r, l, now)
		return
	}
	if ok && r.Method == "GET" && r.URL.Path != "/" {
		switch r.URL.Path {
		case "/ws", "/events":
			a.mu.Unlock()
			a.stream(w, r, id, s)
			return
		case "/download":
			a.mu.Unlock()
			a.download(w)
			return
		case "/api/issues":
			rows := append([]issue{}, a.issues...)
			a.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(rows)
			return
		}
	}
	if ok && r.Method == "POST" && r.URL.Path == "/upload" {
		a.mu.Unlock()
		a.upload(w, r, id, s)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		v := view{Tenant: a.tenant, Script: r.Header.Get("X-Starter-Issues-Script"), links: l, Caption: a.caption, SignedIn: ok, OIDC: a.oidc != nil}
		if ok {
			v.CSRF = s.csrf
			v.Writer = s.writer
			v.Issues = append([]issue(nil), a.issues...)
		} else {
			if flow := value(r, "issues_flow"); flow != "" {
				a.cancelInteraction(flow)
				cookie(w, "issues_flow", "")
			}
			v.CSRF = token()
			cookie(w, "issues_pre", v.CSRF)
		}
		a.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, v)
		return
	}
	if r.Method != "POST" {
		a.mu.Unlock()
		w.WriteHeader(404)
		return
	}
	f := r.PostForm
	if r.URL.Path == "/relay" {
		writer := equal(a.writer, f.Get("password"))
		if ok || !equal(value(r, "issues_pre"), f.Get("csrf")) || (!writer && !equal(a.reader, f.Get("password"))) {
			a.mu.Unlock()
			a.rejectForm(w, l, http.StatusForbidden, "登录未完成，请重新打开登录页，核对该站点的演示口令。")
			return
		}
		defer a.mu.Unlock()
		a.relay(w, r, l, writer)
		return
	} else {
		if !ok || !equal(s.csrf, f.Get("csrf")) {
			a.mu.Unlock()
			a.rejectForm(w, l, http.StatusForbidden, "页面已失效，请返回应用核对当前状态。")
			return
		}
		if r.URL.Path == "/logout" {
			delete(a.sessions, id)
			a.mu.Unlock()
			cookie(w, "issues_session", "")
			cookie(w, "issues_csrf", "")
			fmt.Fprint(w, "已退出 "+a.caption+"，请从控制台重新打开。")
			return
		}
		if !s.writer {
			a.mu.Unlock()
			a.rejectForm(w, l, http.StatusForbidden, "当前为只读访问，未保存更改。")
			return
		}
		switch r.URL.Path {
		case "/issues":
			title := strings.TrimSpace(f.Get("title"))
			if title == "" || len(title) > 200 || len(a.issues) >= 100 {
				a.mu.Unlock()
				a.rejectForm(w, l, http.StatusBadRequest, "未新增事项。请检查标题是否有效，列表最多容纳 100 项。")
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
				a.mu.Unlock()
				a.rejectForm(w, l, http.StatusConflict, "事项已更新或删除，未保存本次更改。请先查看最新列表。")
				return
			}
		default:
			a.mu.Unlock()
			w.WriteHeader(404)
			return
		}
	}
	a.mu.Unlock()
	http.Redirect(w, r, l.URL("/"), http.StatusSeeOther)
}
func main() {
	if len(os.Args) != 2 || os.Args[1] != "serve" {
		os.Exit(2)
	}
	a := &app{tenant: os.Getenv("ISSUES_TENANT"), pending: map[string]interaction{}, caption: os.Getenv("ISSUES_CAPTION"), origin: os.Getenv("ISSUES_ORIGIN"), writer: os.Getenv("ISSUES_WRITER"), reader: os.Getenv("ISSUES_READER"), sessions: map[string]session{}, next: 1}
	configPath := os.Getenv("ISSUES_OIDC_CONFIG")
	if a.tenant == "" || len(a.tenant) > 100 || strings.ContainsAny(a.tenant+a.caption, "\r\n") || a.caption == "" || a.origin == "" ||
		configPath == "" && (len(a.writer) < 20 || len(a.reader) < 20 || a.writer == a.reader) || configPath != "" && (a.writer != "" || a.reader != "") {
		os.Exit(2)
	}
	if configPath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var err error
		a.oidc, err = newNativeOIDC(ctx, configPath, a.origin)
		cancel()
		if err != nil {
			os.Exit(2)
		}
	}
	path, err := os.Executable()
	if err != nil {
		os.Exit(2)
	}
	binary, err := os.Open(path)
	if err != nil {
		os.Exit(2)
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, binary); err != nil {
		os.Exit(2)
	}
	binary.Close()
	a.build = fmt.Sprintf("%x", hash.Sum(nil))
	a.issues = []issue{{1, 1, a.caption + " · 核对接入", false}}
	addr := "127.0.0.1:0"
	if ip := os.Getenv("ISSUES_PRIVATE_IP"); ip != "" {
		parsed := net.ParseIP(ip)
		if parsed == nil || parsed.To4() == nil || !parsed.IsPrivate() || parsed.String() != ip {
			os.Exit(2)
		}
		addr = net.JoinHostPort(ip, "8082")
	}
	ln, err := net.Listen("tcp", addr)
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
<title>{{.Caption}} · {{.Tenant}} · 事项</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#f5f7fa;color:#253247;font:16px/1.6 system-ui,sans-serif}main{max-width:760px;margin:6vh auto;padding:16px}header,article,form{display:flex;align-items:center;gap:12px;flex-wrap:wrap}header,article{justify-content:space-between}section{background:white;border:1px solid #e1e6ed;border-radius:12px;padding:20px;margin:20px 0}h1{font-size:24px;margin:0}h2{font-size:18px}button,input{border:1px solid #c5cfdb;border-radius:6px;padding:10px 14px;font:inherit;max-width:100%}button{min-height:48px;cursor:pointer;background:white;color:#22589e}input{min-width:0;flex:1 1 160px}.primary{background:#185dc1;color:white;border-color:#185dc1}article{border-top:1px solid #e6eaf0;padding:16px 0;overflow-wrap:anywhere}small{color:#536375}button:focus-visible,input:focus-visible{outline:3px solid #2879d3;outline-offset:3px}
</style><main><header><div><small>空间 · {{.Tenant}}</small><h1>{{.Caption}} · 事项</h1></div>
{{if .SignedIn}}<form method="post" action="{{.URL "/logout"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>退出应用</button></form>{{end}}</header>
{{if .Problem}}<section><h2>操作未完成</h2><p>{{.Problem}}</p><a href="{{.URL "/"}}">返回事项应用</a></section>
{{else if .SignedIn}}
{{if .Writer}}<section><form method="post" action="{{.URL "/issues"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><input aria-label="事项名称" name="title" placeholder="要跟进什么？" required maxlength="60"><button class="primary">新增事项</button></form></section>{{else}}<p>只读访问</p>{{end}}
<section><h2>全部事项</h2>{{range .Issues}}<article><div><small>#{{.ID}} · {{if .Done}}已完成{{else}}待处理{{end}}</small><br><span>{{.Title}}</span></div>
{{if $.Writer}}<form method="post" action="{{$.URL "/status"}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="version" value="{{.Version}}"><button>{{if .Done}}重新打开{{else}}完成{{end}}</button><button formaction="{{$.URL "/delete"}}">删除</button></form>{{end}}</article>{{else}}<p>暂无事项</p>{{end}}</section>
<details data-events="{{.URL "/events"}}" data-ws="{{.URL "/ws"}}" data-upload="{{.URL "/upload"}}" data-api="{{.URL "/api/issues"}}"><summary>共享附件</summary>{{if .Writer}}<p><label>选择替换文件（最多 32 MiB）<input type="file"></label></p><button type="button">上传并替换</button><output aria-live="polite"></output>{{end}}<p><a href="{{.URL "/download"}}">下载当前附件</a></p></details><p><button type="button" data-check="{{.Caption}}">检查实时连接</button> <output id="connection" aria-live="polite"></output></p><script defer src="{{.Script}}"></script>
{{else}}<section><h2 id="issues-signin">登录事项应用</h2>{{if .OIDC}}<p>前往身份提供方完成登录；已有登录会话可按组织策略继续使用。</p><form aria-labelledby="issues-signin" method="post" action="{{.URL "/relay"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit" class="primary">使用组织账号登录</button></form>{{else}}<p>使用本部署的演示口令。请勿输入控制台密码。</p><form aria-labelledby="issues-signin" method="post" action="{{.URL "/relay"}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="password" name="password" aria-label="演示口令" autocomplete="current-password" required><button type="submit" class="primary">登录</button></form>{{end}}<form aria-label="取消本页登录" method="post" action="{{.URL "/_starter/cancel-login"}}"><button type="submit">取消登录</button></form><p>直接关闭标签页将按短期过期处理。</p></section>{{end}}</main></html>`))
