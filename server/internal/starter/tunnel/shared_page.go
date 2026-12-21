package tunnel

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"gorm.io/gorm"
)

const pageTTL = 5 * time.Minute

// A reservation includes in-flight entry transactions. Only the committed
// grant is published. Nothing in this store is a replacement for Verify.
type pageStore struct {
	dials   atomic.Uint64
	mu      sync.Mutex
	pages   map[string]*pageContext
	stopped bool
	timers  sync.WaitGroup
	retired []string
}
type pageSource struct {
	host, subject, kind, reference string
	absolute                       int64
}
type pageContext struct {
	id, sourceCookie string
	browserProof     string
	cancelling       bool
	cancelBusy       bool
	oidcGeneration   uint64
	oidcPending      *sharedOIDCFlow
	oidcClaim        *sharedOIDCFlow
	source           pageSource
	// All mutable state is protected by the store lock.
	sessionHash string
	token       string
	binding     pageBinding
	jar         map[string]http.Cookie
	timer       *time.Timer
}
type pageBinding struct {
	entry, deployment, tenant, authority, digest string
	revision                                     int64
	expires                                      time.Time
}

func (s *pageStore) reserve(src pageSource) (*pageContext, error) {
	id, err := randomToken()
	if err != nil {
		return nil, err
	}
	cookie, err := randomToken()
	if err != nil {
		return nil, err
	}
	proof, err := randomToken()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, ErrDraining
	}
	if len(s.pages) >= 32 {
		return nil, ErrCapacity
	}
	n := 0
	for _, other := range s.pages {
		if other.source == src {
			n++
			cookie = other.sourceCookie
		}
	}
	if n >= 4 {
		return nil, ErrCapacity
	}
	if s.pages == nil {
		s.pages = make(map[string]*pageContext)
	}
	p := &pageContext{id: id, source: src, sourceCookie: cookie, browserProof: proof}
	s.pages[id] = p
	return p, nil
}
func (s *pageStore) removeLocked(p *pageContext) {
	if s.pages[p.id] != p {
		return
	}
	if p.timer != nil && p.timer.Stop() {
		s.timers.Done()
	}
	delete(s.pages, p.id)
	p.token = ""
	p.jar = nil
	p.oidcPending, p.oidcClaim = nil, nil
}
func (s *pageStore) discard(p *pageContext) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeLocked(p)
}
func (s *pageStore) drain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	for _, p := range s.pages {
		if p.token != "" {
			s.retired = append(s.retired, tokenHash("gateway", p.token))
		}
		s.removeLocked(p)
	}
}
func (s *pageStore) join(service *Service) error {
	s.timers.Wait()
	if len(s.retired) == 0 {
		return nil
	}
	return retireSessions(service.db, s.retired)
}

// Delete only hashes minted by this Module. A DB outage cannot make a
// discarded page usable; the persisted grant also has the same absolute TTL.
func retireSessions(db *gorm.DB, hashes []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), authorizationTimeout)
	defer cancel()
	return db.WithContext(ctx).Where("token_hash IN ?", hashes).Delete(&gatewaySession{}).Error
}
func (s *pageStore) publish(ctx context.Context, p *pageContext, token string, b pageBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || ctx.Err() != nil || !time.Now().Before(b.expires) || s.pages[p.id] != p {
		return ErrGatewayAuthentication
	}
	p.token = token
	p.sessionHash = tokenHash("gateway", token)
	p.binding = b
	s.timers.Add(1)
	p.timer = time.AfterFunc(time.Until(b.expires), func() { defer s.timers.Done(); s.discard(p) })
	return nil
}
func (s *pageStore) activeLocked(p *pageContext) bool {
	return p != nil && s.pages[p.id] == p && p.token != "" && !p.cancelling && time.Now().Before(p.binding.expires)
}
func (s *pageStore) resolve(r *http.Request, cookie string) (*pageContext, string, error) {
	q, ok := issuesRequest(r.Method, r.URL)
	if !ok || len(r.Trailer) > 0 || len(r.Header.Values("Origin")) > 1 || r.Header.Get("Service-Worker") != "" || (r.URL.Path == "/ws") != (r.Header.Get("Upgrade") != "") {
		return nil, "", ErrGatewayAuthentication
	}
	proofs, err := pageProofCookies(r)
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pages[q.Get("ctx")]
	if !s.activeLocked(p) || proofs[p.id] != p.browserProof || p.sourceCookie != cookie || p.source.host != r.Host || p.binding.deployment != q.Get("deployment") || !time.Now().Before(p.binding.expires) {
		return nil, "", ErrGatewayAuthentication
	}
	return p, p.token, nil
}
func (s *pageStore) matches(p *pageContext, g GatewayGrant, digest string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := g.Application
	if p == nil {
		return !a.Shared
	}
	return s.activeLocked(p) && a.Shared && a.EntryID != nil && p.source == (pageSource{a.PublicHost, g.OwnerID, g.Reference.Kind, g.Reference.Reference, g.Reference.ExpiresAt.UnixMicro()}) &&
		p.binding == (pageBinding{*a.EntryID, a.ID, a.TenantID, g.Authority, digest, a.RoutingRevision, g.ExpiresAt.UTC()}) && time.Now().Before(p.binding.expires)
}

// SharedDialCount counts calls to the real shared broker dialer only.
// It excludes identity verification, health probes and independent sites.
func (m *Module) SharedDialCount() uint64 { return m.pages.dials.Load() }

// Bind the original human decision and exact reviewed machine configuration.
// A reconnect with the same approval can recover. Reapproval cannot revive
// a consumed page or a ticket issued before the withdrawal.
func (s *Service) pageRevision(db *gorm.DB, app Application, d access.Decision) (string, error) {
	if !app.Shared {
		return "", nil
	}
	authority, err := d.AuthorityVersion()
	if err != nil {
		return "", err
	}
	var approval agentApproval
	err = db.Table("starter_tunnel_agent_approvals p").Select("p.*").
		Joins("JOIN starter_tunnel_agents a ON a.id=p.agent_id AND a.tenant_id=p.tenant_id AND a.site_id=p.site_id AND a.generation=p.generation AND a.enabled=TRUE AND a.deleted=FALSE").
		Joins("JOIN starter_tunnel_sites s ON s.id=p.site_id AND s.tenant_id=p.tenant_id AND s.safety_revision=p.site_revision").
		Where("p.tenant_id=? AND p.site_id=? AND p.approved=TRUE", app.TenantID, app.SiteID).Take(&approval).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrAdmissionChanged
	}
	if err != nil {
		return "", err
	}
	return digestJSON(struct {
		Authority, Agent, EntryDigest string
		Generation                    int64
		Proof                         connectionProof
	}{authority, approval.AgentID, s.options.SharedEntryDigests[app.PublicHost], approval.Generation, approvalProof(approval)}), nil
}

// No body inspection, path normalization, arbitrary query forwarding or
// fallback to a website proxy. Only the reviewed adapter speaks these URLs.
func issuesRequest(method string, u *url.URL) (url.Values, bool) {
	if u.RawPath != "" || u.Fragment != "" || u.Opaque != "" || u.Host != "" || u.IsAbs() || len(u.RawQuery) > 256 {
		return nil, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Encode() != u.RawQuery || len(q["ctx"]) != 1 || !validToken(q.Get("ctx")) || len(q["deployment"]) != 1 || !validID(q.Get("deployment")) {
		return nil, false
	}
	switch method + " " + u.Path {
	case "GET /callback":
		return q, len(q) == 3 && len(q["state"]) == 1 && validToken(q.Get("state"))
	case "GET /", "GET /api/issues", "GET /events", "GET /ws", "GET /download",
		"POST /_starter/cancel-login", "POST /relay", "POST /logout", "POST /issues", "POST /status", "POST /delete", "POST /upload":
		return q, len(q) == 2
	}
	return nil, false
}

// Invalidate a single deployment or every page (including reservations)
// backed by the same canonical login. Never select by account name.
func (m *Module) invalidatePages(match func(*pageContext) bool) error {
	var hashes []string
	m.pages.mu.Lock()
	for _, p := range m.pages.pages {
		if match(p) {
			if p.token != "" {
				hashes = append(hashes, tokenHash("gateway", p.token))
			}
			m.pages.removeLocked(p)
		}
	}
	m.pages.mu.Unlock()
	if len(hashes) == 0 {
		return nil
	}
	return retireSessions(m.service.db, hashes)
}
func (m *Module) RevokeSource(kind, reference string) error {
	return m.invalidatePages(func(p *pageContext) bool { return p.source.kind == kind && p.source.reference == reference })
}
func (m *Module) authenticatePage(ctx context.Context, p *pageContext, token, host, digest string) (GatewayGrant, error) {
	_, g, err := m.authenticateGateway(ctx, token, host)
	if err == nil && !m.pages.matches(p, g, digest) {
		err = ErrGatewayAuthentication
	}
	if p == nil || err == nil {
		return g, err
	}
	if errors.Is(err, identity.ErrUnauthenticated) {
		return g, errors.Join(err, m.RevokeSource(p.source.kind, p.source.reference))
	}
	if errors.Is(err, ErrGatewayAuthentication) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrAdmissionChanged) {
		return g, errors.Join(err, m.invalidatePages(func(candidate *pageContext) bool { return candidate == p }))
	}
	// Back-end unavailability fails the request without interpreting an outage
	// as definitive evidence of source logout.
	return g, err
}
