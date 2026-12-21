package tunnel

import (
	"context"
	"html/template"
	"net/http"
	"sort"
)

type pageChoice struct {
	Title, Tenant, Href string
}

var chooser = template.Must(template.New("choose").Parse(`<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>选择事项应用</title><style>body{background:#f5f7fa;color:#253247;font:16px/1.6 system-ui,sans-serif;margin:6vh auto;max-width:42rem;padding:1rem}h1{font-size:24px}a{display:block;background:white;border:1px solid #d5dde7;border-radius:10px;padding:1rem;margin:1rem 0;color:#185dc1;overflow-wrap:anywhere}</style>
<main><h1>选择事项应用</h1>{{range .Choices}}<a href="{{.Href}}">{{.Title}} · {{.Tenant}}</a>{{else}}<p>暂无已打开的应用。请先从控制台选择空间和应用。</p>{{end}}<a href="{{.Console}}">前往控制台打开应用</a></main></html>`))

func (m *Module) choosePage(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	type candidate struct {
		p     *pageContext
		token string
	}
	var candidates []candidate
	proofs, proofErr := pageProofCookies(r)
	if proofErr != nil {
		m.gatewayReject(w, proofErr, "page_cookie")
		return
	}
	if cookie, err := gatewayCookie(r); err == nil {
		m.pages.mu.Lock()
		for _, p := range m.pages.pages {
			if m.pages.activeLocked(p) && proofs[p.id] == p.browserProof && p.source.host == r.Host && p.sourceCookie == cookie {
				candidates = append(candidates, candidate{p, p.token})
			}
		}
		m.pages.mu.Unlock()
	}
	var choices []pageChoice
	for _, c := range candidates {
		grant, err := m.authenticatePage(ctx, c.p, c.token, r.Host, m.options.SharedEntryDigests[r.Host])
		if err != nil {
			continue
		}
		app := grant.Application
		choices = append(choices, pageChoice{app.Title, app.TenantID, "/?ctx=" + c.p.id + "&deployment=" + app.ID})
	}
	sort.Slice(choices, func(i, j int) bool { return choices[i].Tenant < choices[j].Tenant })
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	_ = chooser.Execute(w, struct {
		Choices []pageChoice
		Console string
	}{choices, m.options.ConsoleURL + "/#/starter/tunnel"})
}
