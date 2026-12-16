package tunnel

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"
)

const pageTTL = 5 * time.Minute

// A reservation includes in-flight entry transactions. Only the committed
// grant is published. Nothing in this store is a replacement for Verify.
type pageStore struct {
	dials   atomic.Uint64
	mu      sync.Mutex
	pages   map[string]*pageContext
	stopped bool
}
type pageSource struct {
	host, subject, kind, reference string
	absolute                       int64
}
type pageContext struct {
	id, sourceCookie string
	source           pageSource
	// All mutable state is protected by the store lock.
	token   string
	binding pageBinding
	jar     map[string]http.Cookie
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
	p := &pageContext{id: id, source: src, sourceCookie: cookie}
	s.pages[id] = p
	return p, nil
}
func (s *pageStore) removeLocked(p *pageContext) {
	delete(s.pages, p.id)
	p.token = ""
	p.jar = nil
}
func (s *pageStore) discard(p *pageContext) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeLocked(p)
}
func (s *pageStore) expire(now time.Time, stop bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stop {
		s.stopped = true
	}
	for _, p := range s.pages {
		if stop || p.token != "" && !now.Before(p.binding.expires) {
			s.removeLocked(p)
		}
	}
}
func (s *pageStore) publish(ctx context.Context, p *pageContext, token string, b pageBinding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || ctx.Err() != nil || !time.Now().Before(b.expires) || s.pages[p.id] != p {
		return ErrGatewayAuthentication
	}
	p.token = token
	p.binding = b
	return nil
}
func (s *pageStore) resolve(r *http.Request, cookie string) (*pageContext, string, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["ctx"]) != 1 || len(q["deployment"]) != 1 || !validToken(q.Get("ctx")) {
		return nil, "", ErrGatewayAuthentication
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pages[q.Get("ctx")]
	if p == nil || p.token == "" || p.sourceCookie != cookie || p.source.host != r.Host || p.binding.deployment != q.Get("deployment") || !time.Now().Before(p.binding.expires) {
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
	return s.pages[p.id] == p && a.Shared && a.EntryID != nil && p.source == (pageSource{a.PublicHost, g.OwnerID, g.Reference.Kind, g.Reference.Reference, g.Reference.ExpiresAt.UnixMicro()}) &&
		p.binding == (pageBinding{*a.EntryID, a.ID, a.TenantID, g.Authority, digest, a.RoutingRevision, g.ExpiresAt.UTC()}) && time.Now().Before(p.binding.expires)
}
