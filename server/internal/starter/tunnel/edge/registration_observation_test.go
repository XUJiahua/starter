package edge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegistrationObservationIsFiniteSingleAttemptWithNormalTLS(t *testing.T) {
	for _, mode := range []string{"registered", "http_rejected", "http_unrecognized", "malformed", "oversized", "wrong_ca", "cancelled", "unsafe_output", "existing_output", "invalid_material"} {
		t.Run(mode, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.Chmod(directory, 0700); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch mode {
				case "http_rejected":
					w.WriteHeader(401)
				case "http_unrecognized":
					w.WriteHeader(999)
				case "malformed":
					w.Write([]byte("private-response-marker"))
				case "oversized":
					w.Write([]byte(strings.Repeat("x", 8193)))
				default:
					json.NewEncoder(w).Encode(map[string]any{"agentId": "11111111-1111-4111-8111-111111111111", "generation": 1, "secret": strings.Repeat("s", 43)})
				}
			}))
			defer server.Close()
			trustCertificates(t, server.Certificate())
			cfg := Config{AgentID: "11111111-1111-4111-8111-111111111111", ControlURL: server.URL, CredentialFile: filepath.Join(directory, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
			material := Registration{TenantID: "fixture-tenant", ControlOrigin: server.URL, Version: 2, SiteID: "22222222-2222-4222-8222-222222222222", AgentID: cfg.AgentID, Generation: 1, Token: strings.Repeat("x", 42) + "A", ExpiresAt: time.Now().Add(time.Minute)}
			if mode == "invalid_material" {
				material.Token = "invalid"
			}
			b, err := json.Marshal(material)
			if err != nil {
				t.Fatal(err)
			}
			code := []byte("se1." + base64.RawURLEncoding.EncodeToString(b))
			if mode == "wrong_ca" {
				trustCertificates(t)
			}
			if mode == "existing_output" {
				if err = os.WriteFile(cfg.CredentialFile, []byte("existing-private-marker"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "unsafe_output" {
				if err = os.Chmod(directory, 0755); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "cancelled" {
				cancel()
			}
			observation, err := RegisterObserved(ctx, cfg, code)
			want := RegistrationObservation{Stage: "complete", Code: "registered"}
			wantCalls := int32(1)
			switch mode {
			case "http_rejected":
				want = RegistrationObservation{Stage: "response_status", Code: "http_rejected", HTTPStatus: 401}
			case "http_unrecognized":
				want = RegistrationObservation{Stage: "response_status", Code: "http_rejected"}
			case "malformed":
				want = RegistrationObservation{Stage: "credential_validation", Code: "invalid_response"}
			case "oversized":
				want = RegistrationObservation{Stage: "response_body", Code: "invalid_response"}
			case "wrong_ca":
				want = RegistrationObservation{Stage: "request_transport", Code: "tls_verification"}
				wantCalls = 0
			case "cancelled":
				want = RegistrationObservation{Stage: "request_transport", Code: "cancelled"}
				wantCalls = 0
			case "unsafe_output", "existing_output":
				want = RegistrationObservation{Stage: "private_output", Code: "invalid_configuration"}
				wantCalls = 0
			case "invalid_material":
				want = RegistrationObservation{Stage: "registration_material", Code: "invalid_configuration"}
				wantCalls = 0
			}
			if observation != want || calls.Load() != wantCalls {
				t.Fatalf("unexpected finite observation or request count: %+v, %d", observation, calls.Load())
			}
			if mode == "registered" {
				if err != nil {
					t.Fatal("valid registration failed")
				}
			} else if !errors.Is(err, ErrEnrollment) && !errors.Is(err, ErrAgentConfig) {
				t.Fatal("original enrollment/configuration error contract changed")
			}
			encoded, e := json.Marshal(observation)
			if e != nil {
				t.Fatal(e)
			}
			for _, private := range []string{server.URL, directory, material.Token, "private-response-marker", "existing-private-marker", strings.Repeat("s", 43)} {
				if len(private) >= 16 && strings.Contains(string(encoded), private) {
					t.Fatal("observation leaked private data")
				}
			}
			if mode == "existing_output" {
				b, e := os.ReadFile(cfg.CredentialFile)
				if e != nil || string(b) != "existing-private-marker" {
					t.Fatal("existing credential modified")
				}
			}
		})
	}
}
