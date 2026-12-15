package edge

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func diagnosticConfig(t *testing.T, target string) Config {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	return Config{ControlURL: "https://control.invalid", CredentialFile: filepath.Join(t.TempDir(), "missing-credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: u.Hostname(), Ports: []int{port}}}}
}

func TestLocalDiagnosisWithoutCredentialIsReachabilityNotBusinessHealth(t *testing.T) {
	var calls atomic.Int32
	var status atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "HEAD" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("diagnosis sent credentials or a non-HEAD request")
		}
		w.Header().Set("Location", "http://must-not-follow.invalid/private-response-marker")
		w.WriteHeader(int(status.Load()))
	}))
	defer server.Close()
	for _, wanted := range []int{503, 302} {
		status.Store(int32(wanted))
		before := calls.Load()
		report := Diagnose(context.Background(), diagnosticConfig(t, server.URL), DiagnoseInput{TargetURL: server.URL})
		if !report.Reachable || report.Code != "target_reachable" || report.HTTPStatus != wanted || report.Healthy != nil || report.Online != nil || report.Scope != "local-target" || calls.Load() != before+1 {
			t.Fatalf("unexpected finite diagnosis: %+v", report)
		}
		b, _ := json.Marshal(report)
		for _, forbidden := range []string{"127.0.0.1", "private-response-marker", "missing-credential", "control.invalid"} {
			if strings.Contains(string(b), forbidden) {
				t.Fatal("normal report leaked a target, path or response value")
			}
		}
	}
}

func TestLocalDiagnosisPinsOneDNSSetAndRejectsMixedACLBeforeDial(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(204) }))
	defer server.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	target := "http://local-fixture.invalid:" + port
	cfg := diagnosticConfig(t, target)
	for _, mixed := range []bool{true, false} {
		lookups := 0
		lookup := func(context.Context, string, string) ([]netip.Addr, error) {
			lookups++
			if lookups > 1 {
				return nil, errors.New("must not resolve again after approval")
			}
			ips := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
			if mixed {
				ips = append(ips, netip.MustParseAddr("169.254.169.254"))
			}
			return ips, nil
		}
		report := diagnose(context.Background(), cfg, DiagnoseInput{TargetURL: target}, lookup)
		if lookups != 1 || mixed && (report.Code != "acl_denied" || report.Stage != "acl" || calls.Load() != 0) || !mixed && (!report.Reachable || calls.Load() != 1) {
			t.Fatalf("DNS pin/ACL diagnosis failed: %+v", report)
		}
	}
}

func TestLocalDiagnosisNormalTargetCAAndHostnameValidation(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "target-ca.crt")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, trusted := range []bool{false, true} {
		input := DiagnoseInput{TargetURL: server.URL}
		if trusted {
			input.TargetCAFile = ca
		}
		report := Diagnose(context.Background(), diagnosticConfig(t, server.URL), input)
		if trusted && (!report.Reachable || report.HTTPStatus != 204) || !trusted && (report.Code != "target_tls_rejected" || report.Stage != "tls") {
			t.Fatalf("target CA validation changed: %+v", report)
		}
	}
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "https://"))
	target := "https://wrong-fixture.invalid:" + port
	report := diagnose(context.Background(), diagnosticConfig(t, target), DiagnoseInput{TargetURL: target, TargetCAFile: ca}, func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	})
	if report.Code != "target_tls_rejected" || report.Reachable {
		t.Fatal("hostname validation bypassed")
	}
}

func TestLocalDiagnosisRejectsArbitraryPathsAndReportsDNSFailureWithoutRawError(t *testing.T) {
	cfg := diagnosticConfig(t, "http://local-fixture.invalid:8080")
	for _, target := range []string{"http://user:private-marker@local-fixture.invalid:8080", "http://local-fixture.invalid:8080/private-marker", "http://local-fixture.invalid:8080?private-marker", "file:///private-marker", "http://LOCAL-FIXTURE.invalid:8080"} {
		calls := 0
		report := diagnose(context.Background(), cfg, DiagnoseInput{TargetURL: target}, func(context.Context, string, string) ([]netip.Addr, error) { calls++; return nil, nil })
		if report.Code != "invalid_configuration" || calls != 0 {
			t.Fatal("invalid target reached DNS")
		}
	}
	report := diagnose(context.Background(), cfg, DiagnoseInput{TargetURL: "http://local-fixture.invalid:8080"}, func(context.Context, string, string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "private-marker", Name: "private-marker"}
	})
	b, _ := json.Marshal(report)
	if report.Code != "dns_failed" || report.Stage != "dns" || strings.Contains(string(b), "private-marker") {
		t.Fatal("DNS failure classification leaked its raw error")
	}
}

func TestLocalDiagnosisControlReachabilityDoesNotClaimAuthenticatedWSS(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/starter/tunnel/agent/connect" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("control preflight changed route or read credentials")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "control-ca.crt")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := diagnosticConfig(t, server.URL)
	cfg.ControlURL = server.URL
	for _, trusted := range []bool{false, true} {
		if trusted {
			cfg.CAFile = ca
		}
		report := Diagnose(context.Background(), cfg, DiagnoseInput{})
		if trusted && (!report.Reachable || report.Stage != "control_wss" || report.Code != "control_authentication_required" || report.Online != nil || report.HTTPStatus != 401) || !trusted && (report.Reachable || report.Code != "control_tls_rejected") {
			t.Fatalf("control preflight overstated connection or weakened TLS: %+v", report)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("TLS rejection reached protected HTTP route")
	}
}

func TestLocalDiagnosisControlTLSFailureIsNotTCPFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400) }))
	defer server.Close()
	cfg := diagnosticConfig(t, server.URL)
	cfg.ControlURL = strings.Replace(server.URL, "http:", "https:", 1)
	report := Diagnose(context.Background(), cfg, DiagnoseInput{})
	if report.Stage != "control_tls" || report.Code != "control_tls_rejected" || report.Reachable {
		t.Fatalf("successful TCP followed by failed TLS was misclassified: %+v", report)
	}
}

func TestLocalDiagnosisCancellationJoinsOwnedSocketAndBoundsHeaderResponse(t *testing.T) {
	entered, release, joined := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-release }))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		defer close(joined)
		select {
		case <-entered:
			cancel()
		case <-ctx.Done():
		}
	}()
	report := Diagnose(ctx, diagnosticConfig(t, server.URL), DiagnoseInput{TargetURL: server.URL})
	close(release)
	server.Close()
	<-joined
	if report.Code != "cancelled" || report.Stage != "http" || report.Reachable {
		t.Fatalf("cancelled diagnosis completed as reachable: %+v", report)
	}
	large := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Large", strings.Repeat("private-marker", 2048))
	}))
	defer large.Close()
	report = Diagnose(context.Background(), diagnosticConfig(t, large.URL), DiagnoseInput{TargetURL: large.URL})
	if report.Reachable || report.Code != "target_http_unavailable" {
		t.Fatal("oversized headers were accepted")
	}

	ctx, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	<-ctx.Done()
	report = Diagnose(ctx, diagnosticConfig(t, large.URL), DiagnoseInput{TargetURL: large.URL})
	if report.Code != "timeout" {
		t.Fatal("expired deadline was not reported")
	}
}

func TestLocalDiagnosisDNSDetailsAreExplicitAndBounded(t *testing.T) {
	cfg := diagnosticConfig(t, "http://local-fixture.invalid:8080")
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
	}
	input := DiagnoseInput{TargetURL: "http://local-fixture.invalid:8080"}
	if report := diagnose(context.Background(), cfg, input, lookup); len(report.Resolved) != 0 {
		t.Fatal("default diagnosis included internal answers")
	}
	input.Details = true
	if report := diagnose(context.Background(), cfg, input, lookup); report.Code != "acl_denied" || len(report.Resolved) != 1 {
		t.Fatal("local opt-in details missing")
	}
	lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		ips := make([]netip.Addr, 9)
		for i := range ips {
			ips[i] = netip.MustParseAddr("127.0.0.1")
		}
		return ips, nil
	}
	if report := diagnose(context.Background(), cfg, input, lookup); report.Code != "dns_answer_limit" || len(report.Resolved) != 0 {
		t.Fatal("DNS answer bound bypassed")
	}
}
