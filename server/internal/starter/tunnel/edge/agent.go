package edge

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/egressproxy"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/transportevent"
)

// testRootCAs is nil in production, so every TLS connection uses the operating
// system trust store. Starter has no CA file configuration; only tests set it.
var testRootCAs *x509.CertPool

var ErrAgentConfig = errors.New("invalid edge configuration")
var ErrEnrollment = errors.New("edge registration incomplete: check control registration and local credential before rotating")

type Config struct {
	AgentID        string `json:"agentId,omitempty"`
	ControlURL     string `json:"controlURL"`
	CredentialFile string `json:"credentialFile"`
	Rules          []Rule `json:"rules"`
	TunnelProxy    string `json:"tunnelProxy,omitempty"`
}
type Credential struct {
	Format        string `json:"format"`
	ControlOrigin string `json:"controlOrigin"`
	AgentID       string `json:"agentId"`
	Generation    int64  `json:"generation"`
	Secret        string `json:"secret"`
}
type Registration struct {
	ControlOrigin string    `json:"controlOrigin"`
	TenantID      string    `json:"tenantId"`
	SiteID        string    `json:"siteId"`
	AgentID       string    `json:"agentId"`
	Generation    int64     `json:"generation"`
	Version       int64     `json:"version"`
	Token         string    `json:"token"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

func LoadConfig(path string) (Config, error) {
	var cfg Config
	if !filepath.IsAbs(path) || path != filepath.Clean(path) {
		return cfg, ErrAgentConfig
	}
	// Validate and read the very same descriptor. A FIFO cannot hold the
	// registration command open and the last path component may not be a link.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return cfg, ErrAgentConfig
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() > 32768 {
		return cfg, ErrAgentConfig
	}
	owner := st.Sys().(*syscall.Stat_t).Uid
	if owner != 0 && owner != uint32(os.Geteuid()) {
		return cfg, ErrAgentConfig
	}
	b, err := io.ReadAll(io.LimitReader(f, 32769))
	if err != nil || int64(len(b)) != st.Size() {
		return cfg, ErrAgentConfig
	}
	return ParseConfig(b)
}

// ParseConfig lets delivery validate the same immutable input bytes it writes,
// without reopening a caller path after validation.
func ParseConfig(b []byte) (Config, error) {
	var cfg Config
	if len(b) > 32768 {
		return cfg, ErrAgentConfig
	}
	if httpinput.Decode(b, &cfg) != nil {
		return cfg, ErrAgentConfig
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil || bytes.Equal(bytes.TrimSpace(fields["tunnelProxy"]), []byte("null")) {
		return Config{}, ErrAgentConfig
	}
	if _, _, e := cfg.validate(); e != nil {
		return Config{}, e
	}
	return cfg, nil
}
func (cfg Config) validate() (*url.URL, *Policy, error) {
	if _, e := egressproxy.Parse(cfg.TunnelProxy); e != nil {
		return nil, nil, ErrAgentConfig
	}
	u, e := agentmeta.ConsoleOrigin(cfg.ControlURL)
	if e != nil || u.Scheme != "https" || u.String() != cfg.ControlURL || cfg.AgentID != "" && !agentmeta.CanonicalUUID(cfg.AgentID) || !filepath.IsAbs(cfg.CredentialFile) || filepath.Clean(cfg.CredentialFile) != cfg.CredentialFile {
		return nil, nil, ErrAgentConfig
	}
	policy, e := NewPolicy(cfg.Rules, nil)
	if e != nil {
		return nil, nil, ErrAgentConfig
	}
	return u, policy, nil
}

// Register accepts one code in memory and never replays a lost exchange.
func Register(ctx context.Context, cfg Config, code []byte) error {
	return register(ctx, cfg, code, nil)
}

// RegistrationObservation contains finite classifications only. It never retains
// an underlying error, address, path, response body or one-time material.
type RegistrationObservation struct {
	Stage      string `json:"stage"`
	Code       string `json:"code"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
}

// RegisterObserved performs the same single attempt as Register. Observation
// cannot cause a retry or change credential consumption/storage semantics.
func RegisterObserved(ctx context.Context, cfg Config, code []byte) (RegistrationObservation, error) {
	var observation RegistrationObservation
	err := register(ctx, cfg, code, &observation)
	if err == nil {
		observation = RegistrationObservation{Stage: "complete", Code: "registered"}
	}
	return observation, err
}

func register(ctx context.Context, cfg Config, code []byte, observation *RegistrationObservation) error {
	note := func(stage, code string, status int) {
		if status < 100 || status > 599 {
			status = 0
		}
		if observation != nil {
			*observation = RegistrationObservation{Stage: stage, Code: code, HTTPStatus: status}
		}
	}
	note("configuration", "invalid_configuration", 0)
	u, _, e := cfg.validate()
	if e != nil {
		return e
	}
	note("registration_material", "invalid_configuration", 0)
	material, e := DecodeEnrollmentCode(code, cfg.AgentID, cfg.ControlURL)
	if e != nil {
		return e
	}
	note("private_output", "invalid_configuration", 0)
	store, e := openStore(cfg, true)
	if e != nil {
		return e
	}
	defer store.close()
	old, before, e := store.read()
	if e != nil || old.Generation >= material.Generation {
		return ErrAgentConfig
	}
	out, temp, e := store.reserve()
	if e != nil {
		return e
	}
	defer func() {
		out.Close()
		store.root.Remove(temp)
	}()
	note("request_encoding", "invalid_configuration", 0)
	requestBody, e := json.Marshal(struct {
		TenantID string `json:"tenantId"`
		SiteID   string `json:"siteId"`
		AgentID  string `json:"agentId"`
		Token    string `json:"token"`
	}{material.TenantID, material.SiteID, material.AgentID, material.Token})
	if e != nil {
		return ErrAgentConfig
	}
	u.Path = "/api/starter/tunnel/agent/enroll"
	req, e := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(requestBody))
	if e != nil {
		return ErrAgentConfig
	}
	req.Header.Set("Content-Type", "application/json")
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: testRootCAs}, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	note("request_transport", "transport_unavailable", 0)
	response, e := client.Do(req)
	if e != nil {
		code, _ := transportevent.Classify(e)
		note("request_transport", code, 0)
		return ErrEnrollment
	}
	defer response.Body.Close()
	note("response_status", "http_rejected", response.StatusCode)
	if response.StatusCode != 200 {
		return ErrEnrollment
	}
	note("response_body", "invalid_response", 0)
	raw, e := io.ReadAll(io.LimitReader(response.Body, 8193))
	if e != nil || len(raw) > 8192 {
		return ErrEnrollment
	}
	note("credential_validation", "invalid_response", 0)
	var device struct {
		AgentID    string `json:"agentId"`
		Generation int64  `json:"generation"`
		Secret     string `json:"secret"`
	}
	if !exactFields(raw, &device, "agentId", "generation", "secret") || device.AgentID != material.AgentID || device.Generation != material.Generation || !validOpaque(device.Secret) {
		return ErrEnrollment
	}
	encoded, e := json.Marshal(Credential{Format: CredentialFormat, ControlOrigin: cfg.ControlURL, AgentID: device.AgentID, Generation: device.Generation, Secret: device.Secret})
	if e != nil {
		return ErrEnrollment
	}
	note("credential_write", "private_storage", 0)
	if _, e = out.Write(encoded); e != nil {
		return ErrEnrollment
	}
	note("credential_sync", "private_storage", 0)
	if e = out.Sync(); e != nil {
		return ErrEnrollment
	}
	note("credential_close", "private_storage", 0)
	st, e := out.Stat()
	if e != nil {
		return ErrEnrollment
	}
	if e = out.Close(); e != nil {
		return ErrEnrollment
	}
	note("credential_publish", "private_storage", 0)
	return store.publish(temp, st, old, before)
}

// Run opens only outbound WSS and approved local TCP targets. Logs are fixed
// status strings; request errors and credentials never enter the event callback.
type StatusEvent struct {
	At         time.Time `json:"at"`
	Status     string    `json:"status"`
	Code       string    `json:"code"`
	Attempt    uint64    `json:"attempt"`
	Generation int64     `json:"generation"`
	CloseCode  int       `json:"closeCode,omitempty"`
	HTTPStatus int       `json:"httpStatus,omitempty"`
}

// Run retains the fixed-status callback API used by protocol callers.
func Run(ctx context.Context, cfg Config, event func(string)) error {
	return RunObserved(ctx, cfg, func(e StatusEvent) {
		if event != nil && (e.Status == "connected" || e.Status == "disconnected") {
			event(e.Status)
		}
	})
}

// RunObserved adds a timestamp and finite close class on the same caller, without
// another worker, socket, raw error log or protocol change.
func RunObserved(ctx context.Context, cfg Config, event func(StatusEvent)) error {
	return RunObservedWithBuild(ctx, cfg, agentmeta.Current(), event)
}

// RunObservedWithBuild is the construction seam for an explicitly supplied
// immutable build identity. It never changes credentials, ACL or admission.
// The command uses Current's compiled metadata; tests supply their fixed build.
func RunObservedWithBuild(ctx context.Context, cfg Config, build agentmeta.Info, event func(StatusEvent)) error {
	u, policy, hello, e := runtimeMetadata(cfg, build)
	if e != nil {
		return e
	}
	store, e := openStore(cfg, false)
	if e != nil {
		return e
	}
	defer store.close()
	credential, e := store.required()
	if e != nil {
		return e
	}
	if event == nil {
		event = func(StatusEvent) {}
	}
	u.Scheme = "wss"
	u.Path = "/api/starter/tunnel/agent/connect"
	dialer, e := tunnelDialer(cfg)
	if e != nil {
		return e
	}
	retry := time.Second
	var attempt uint64
	emit := func(status string, err error) {
		code, closeCode := transportevent.Classify(err)
		statusCode := 0
		var handshake *handshakeFailure
		if errors.As(err, &handshake) {
			code = "handshake_rejected"
			if handshake.status >= 100 && handshake.status <= 599 {
				statusCode = handshake.status
			}
		}
		event(StatusEvent{At: time.Now().UTC(), Status: status, Code: code, Attempt: attempt, Generation: credential.Generation, CloseCode: closeCode, HTTPStatus: statusCode})
	}
	for ctx.Err() == nil {
		if current, err := store.required(); err != nil || current != credential {
			return ErrAgentConfig
		}
		attempt++
		connected := false
		e = connectTunnelWithHello(ctx, u.String(), http.Header{"Authorization": []string{"Bearer " + credential.Secret}}, dialer, policy.DialContext, func() { connected = true; emit("connected", nil) }, &handshake{hello, credential.AgentID, credential.Generation})
		if ctx.Err() != nil {
			emit("stopped", ctx.Err())
			return nil
		}
		emit("disconnected", e)
		if connected {
			retry = time.Second
		} else {
			retry *= 2
			if retry > 30*time.Second {
				retry = 30 * time.Second
			}
		}
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil
		case <-timer.C:
		}
	}
	return nil
}
