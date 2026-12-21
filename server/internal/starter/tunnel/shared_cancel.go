package tunnel

import (
	"context"
	"html/template"
	"net/http"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

const pageCancelPath = "/_starter/cancel-login"

// This is a local reduction of a precisely owned capability. It never creates
// identity, accesses a target, or relaxes ordinary live authentication/fences.
func (m *Module) cancelSharedPage(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", 405)
		return
	}
	q, ok := issuesRequest(r.Method, r.URL)
	if !ok || r.URL.Path != pageCancelPath || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "https://"+r.Host || len(r.Trailer) > 0 || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		http.Error(w, "invalid cancellation", 400)
		return
	}
	// Real server requests with exact zero-length framing use NoBody. Reject
	// any supplied reader without attempting an unbounded speculative read.
	if r.Body != nil && r.Body != http.NoBody {
		http.Error(w, "invalid cancellation", 400)
		return
	}
	group, err := gatewayCookie(r)
	if err != nil {
		m.gatewayReject(w, err, "page_cookie")
		return
	}
	proofs, err := pageProofCookies(r)
	if err != nil {
		m.gatewayReject(w, err, "page_cookie")
		return
	}
	m.pages.mu.Lock()
	p := m.pages.pages[q.Get("ctx")]
	if p == nil {
		m.pages.mu.Unlock()
		m.cancelPageResult(w, r, http.StatusGone, false)
		return
	}
	if p.token == "" || !time.Now().Before(p.binding.expires) || p.source.host != r.Host || p.sourceCookie != group || proofs[p.id] != p.browserProof || p.binding.deployment != q.Get("deployment") {
		m.pages.mu.Unlock()
		m.gatewayReject(w, ErrGatewayAuthentication, "page_cookie")
		return
	}
	// Deny before admission. A full gateway cannot keep this page usable.
	p.cancelling = true
	p.jar = nil
	p.oidcPending, p.oidcClaim = nil, nil
	if p.cancelBusy {
		m.pages.mu.Unlock()
		m.cancelPageResult(w, r, http.StatusServiceUnavailable, true)
		return
	}
	p.cancelBusy = true
	m.pages.mu.Unlock()
	defer func() { m.pages.mu.Lock(); p.cancelBusy = false; m.pages.mu.Unlock() }()
	release, err := m.acquireGateway(ctx)
	if err != nil {
		m.cancelPageResult(w, r, http.StatusServiceUnavailable, true)
		return
	}
	defer release()
	err = m.service.cancelPageSession(ctx, p)
	if err != nil {
		m.cancelPageResult(w, r, http.StatusServiceUnavailable, true)
		return
	}
	m.pages.discard(p)
	http.SetCookie(w, expiredPageCookie(p.id))
	m.cancelPageResult(w, r, http.StatusOK, false)
}

func (s *Service) cancelPageSession(ctx context.Context, p *pageContext) error {
	// Snapshot immutable ownership and token before the timer may discard p.
	sctx, cancel := context.WithTimeout(ctx, authorizationTimeout)
	defer cancel()
	return identitystore.Locked(sctx, s.db, func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if !now.Before(p.binding.expires) {
			return ErrGatewayAuthentication
		}
		// pageSource stores the canonical microsecond deadline. Read the row
		// under the namespace lock and use its actual stored timestamp in DELETE,
		// so SQLite nanoseconds and PostgreSQL microseconds bind identically.
		var row gatewaySession
		match := tx.Where("token_hash=? AND tenant_id=? AND owner_id=? AND application_id=? AND application_version=? AND public_host=? AND session_kind=? AND session_reference=? AND expires_at=?", p.sessionHash, p.binding.tenant, p.source.subject, p.binding.deployment, p.binding.revision, p.source.host, p.source.kind, p.source.reference, p.binding.expires)
		if err := match.Take(&row).Error; err != nil {
			return err
		}
		if row.SessionExpiresAt.UnixMicro() != p.source.absolute {
			return ErrGatewayAuthentication
		}
		result := tx.Where("token_hash=? AND session_expires_at=? AND expires_at=?", row.TokenHash, row.SessionExpiresAt, row.ExpiresAt).Delete(&gatewaySession{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrGatewayAuthentication
		}
		// Actor is the original server-bound owner, not a claim of live login now.
		return writeAudit(tx, p.binding.tenant, p.source.subject, "pages.cancel", p.id)
	})
}

func (m *Module) cancelPageResult(w http.ResponseWriter, r *http.Request, status int, retry bool) {
	title, message := "已取消登录", "此页的登录上下文已失效。其他已打开的应用不受影响。"
	if status == http.StatusServiceUnavailable {
		title = "请确认取消结果"
		message = "此页已禁用，持久清理尚未确认。请点击下方按钮重试确认。"
	}
	if status == http.StatusGone {
		title = "登录上下文已不存在"
		message = "此页已不可用。本次未确认持久清理结果，请从控制台重新打开应用。"
	}
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	action := ""
	if retry {
		action = pageCancelPath + "?" + r.URL.RawQuery
	}
	_ = cancelledPage.Execute(w, struct{ Title, Message, Action, Console string }{title, message, action, m.options.ConsoleURL + "/#/starter/tunnel"})
}

var cancelledPage = template.Must(template.New("cancelled").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}}</title><style>body{background:#f5f7fa;color:#253247;font:16px/1.6 system-ui,sans-serif;margin:6vh auto;max-width:42rem;padding:1rem}main{background:white;border:1px solid #d5dde7;border-radius:12px;padding:1.5rem}h1{font-size:1.5rem}a{color:#185dc1;display:block;padding:.75rem 0;overflow-wrap:anywhere}button{font:inherit;min-height:48px;padding:.5rem 1rem;color:white;background:#185dc1;border:1px solid #185dc1;border-radius:6px}button:focus-visible,a:focus-visible{outline:3px solid #2879d3;outline-offset:3px}</style><main><h1>{{.Title}}</h1><p>{{.Message}}</p>{{if .Action}}<form method="post" action="{{.Action}}" aria-label="确认取消结果"><button type="submit">重试确认取消</button></form>{{end}}<a href="/">选择其他应用</a><a href="{{.Console}}">前往控制台重新打开应用</a></main></html>`))
