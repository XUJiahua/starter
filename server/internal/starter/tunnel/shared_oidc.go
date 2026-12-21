package tunnel

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

const sharedOIDCCallbackPrefix = "/_starter/oidc/callback/"

// Generation and deadline are assigned before an authorized relay is dialled.
// No upstream timestamp or response-arrival ordering selects the current flow.
type sharedOIDCRequest struct {
	approval   sharedOIDCApproval
	generation uint64
	expires    time.Time
}

type sharedOIDCFlow struct {
	request    sharedOIDCRequest
	state      string
	consumedBy string
}

func (s *pageStore) beginOIDC(p *pageContext, approval sharedOIDCApproval) (*sharedOIDCRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.activeLocked(p) || p.oidcGeneration == ^uint64(0) {
		return nil, ErrGatewayAuthentication
	}
	p.oidcGeneration++
	p.oidcPending, p.oidcClaim = nil, nil
	expires := time.UnixMicro(minTime(p.binding.expires, time.Now().Add(time.Minute)).UnixMicro()).UTC()
	return &sharedOIDCRequest{approval, p.oidcGeneration, expires}, nil
}

func (s *pageStore) oidcRequestValid(p *pageContext, request *sharedOIDCRequest) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeLocked(p) && request != nil && request.generation == p.oidcGeneration && time.Now().Before(request.expires)
}

func (request *sharedOIDCRequest) redirect(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || strings.Contains(raw, "#") || u.RawPath != "" || u.Fragment != "" || u.User != nil ||
		u.Opaque != "" || u.Scheme+"://"+u.Host+u.Path != request.approval.issuer+"/protocol/openid-connect/auth" {
		return "", ErrGatewayAuthentication
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 8 {
		return "", ErrGatewayAuthentication
	}
	for _, key := range []string{"response_type", "client_id", "redirect_uri", "scope", "state", "nonce", "code_challenge", "code_challenge_method"} {
		if len(q[key]) != 1 {
			return "", ErrGatewayAuthentication
		}
	}
	if q.Get("response_type") != "code" || q.Get("client_id") != request.approval.client ||
		q.Get("redirect_uri") != request.approval.callback || q.Get("scope") != "openid profile email" ||
		q.Get("code_challenge_method") != "S256" || !validToken(q.Get("state")) || !validToken(q.Get("nonce")) || !validToken(q.Get("code_challenge")) {
		return "", ErrGatewayAuthentication
	}
	return q.Get("state"), nil
}

// Called with the page store locked, after validating the complete cookie batch.
func (s *pageStore) recordOIDCLocked(p *pageContext, request *sharedOIDCRequest, state string) error {
	if !s.activeLocked(p) || request.generation != p.oidcGeneration || !time.Now().Before(request.expires) {
		return ErrGatewayAuthentication
	}
	for _, other := range s.pages {
		for _, flow := range []*sharedOIDCFlow{other.oidcPending, other.oidcClaim} {
			if flow != nil && flow.state == state {
				return ErrGatewayAuthentication
			}
		}
	}
	p.oidcPending = &sharedOIDCFlow{request: *request, state: state}
	return nil
}

func boundedOIDCValue(value string, limit int) bool {
	if len(value) < 1 || len(value) > limit {
		return false
	}
	for _, c := range value {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

// Native IdP callbacks have their own closed grammar; ordinary business/local
// callback routes retain their original 256-byte query contract.
func sharedOIDCQuery(r *http.Request) (url.Values, error) {
	u := r.URL
	if r.Method != http.MethodGet || u.IsAbs() || u.Host != "" || u.RawPath != "" || u.Opaque != "" || u.Fragment != "" ||
		!strings.HasPrefix(u.Path, sharedOIDCCallbackPrefix) || !validID(strings.TrimPrefix(u.Path, sharedOIDCCallbackPrefix)) ||
		len(u.RawQuery) > 8192 || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		(r.Body != nil && r.Body != http.NoBody) || len(r.Header.Values("Origin")) > 1 || r.Header.Get("Service-Worker") != "" {
		return nil, ErrGatewayAuthentication
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["state"]) != 1 || !validToken(q.Get("state")) {
		return nil, ErrGatewayAuthentication
	}
	for key, values := range q {
		if len(values) != 1 {
			return nil, ErrGatewayAuthentication
		}
		switch key {
		case "state":
		case "code":
			if !boundedOIDCValue(values[0], 4096) {
				return nil, ErrGatewayAuthentication
			}
		case "iss":
			if !boundedOIDCValue(values[0], 512) {
				return nil, ErrGatewayAuthentication
			}
		case "session_state":
			if !boundedOIDCValue(values[0], 256) {
				return nil, ErrGatewayAuthentication
			}
		case "error":
			if !validSharedClient(values[0]) {
				return nil, ErrGatewayAuthentication
			}
		case "error_description":
			if len(values[0]) > 1024 {
				return nil, ErrGatewayAuthentication
			}
		default:
			return nil, ErrGatewayAuthentication
		}
	}
	if (q.Get("code") == "") == (q.Get("error") == "") || q.Get("code") != "" && len(q["error_description"]) != 0 {
		return nil, ErrGatewayAuthentication
	}
	return q, nil
}

func (s *pageStore) resolveOIDC(r *http.Request, group, digest string) (*pageContext, string, *sharedOIDCFlow, error) {
	q, err := sharedOIDCQuery(r)
	if err != nil {
		return nil, "", nil, err
	}
	proofs, err := pageProofCookies(r)
	if err != nil {
		return nil, "", nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var found *pageContext
	for _, p := range s.pages {
		f := p.oidcPending
		if f == nil || f.state != q.Get("state") || p.source.host != r.Host {
			continue
		}
		if found != nil {
			return nil, "", nil, ErrGatewayAuthentication
		}
		found = p
	}
	if found == nil || !s.activeLocked(found) || found.sourceCookie != group || proofs[found.id] != found.browserProof {
		return nil, "", nil, ErrGatewayAuthentication
	}
	f := found.oidcPending
	if f.request.generation != found.oidcGeneration || !time.Now().Before(f.request.expires) || f.request.approval.entryDigest != digest ||
		f.request.approval.callback != "https://"+r.Host+r.URL.Path || len(q["iss"]) != 0 && q.Get("iss") != f.request.approval.issuer {
		return nil, "", nil, ErrGatewayAuthentication
	}
	return found, found.token, f, nil
}

func (s *pageStore) oidcValidLocked(p *pageContext, flow *sharedOIDCFlow, requestID string) bool {
	return s.activeLocked(p) && flow != nil && flow.request.generation == p.oidcGeneration && time.Now().Before(flow.request.expires) &&
		(p.oidcPending == flow && flow.consumedBy == "" || p.oidcClaim == flow && flow.consumedBy == requestID)
}

func (s *pageStore) oidcValid(p *pageContext, flow *sharedOIDCFlow, requestID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oidcValidLocked(p, flow, requestID)
}

func (s *pageStore) consumeOIDC(p *pageContext, flow *sharedOIDCFlow, requestID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if requestID == "" || !s.oidcValidLocked(p, flow, requestID) || p.oidcPending != flow || flow.consumedBy != "" {
		return ErrGatewayAuthentication
	}
	flow.consumedBy = requestID
	p.oidcPending, p.oidcClaim = nil, flow
	return nil
}

// Called only after an exact pending callback is claimed. Query credentials are
// forwarded privately to this RP, never stored in normal receipts or logs.
func sharedOIDCForward(r *http.Request, p *pageContext) *http.Request {
	copy := r.Clone(r.Context())
	u := *r.URL
	q, _ := url.ParseQuery(u.RawQuery)
	q.Del("error_description")
	if q.Get("error") != "" {
		q.Set("error", "authentication_failed")
	}
	q.Set("ctx", p.id)
	q.Set("deployment", p.binding.deployment)
	u.Path = "/oidc/callback"
	u.RawQuery = q.Encode()
	copy.URL, copy.RequestURI = &u, u.RequestURI()
	return copy
}
