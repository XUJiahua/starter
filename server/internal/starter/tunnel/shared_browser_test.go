package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func sharedEdge(t *testing.T, f *serviceFixture, m *Module, view SetupView, pem []byte) {
	t.Helper()
	require := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	require(os.Chmod(dir, 0700))
	ca := filepath.Join(dir, "ca.pem")
	require(os.WriteFile(ca, pem, 0600))
	tenant := view.Application.TenantID
	mat, err := f.s.RotateAgent(f.alice, tenant, view.Agent.ID, view.Agent.Version)
	require(err)
	data, err := json.Marshal(mat)
	require(err)
	file := filepath.Join(dir, "material.json")
	require(os.WriteFile(file, data, 0600))
	_, port, err := net.SplitHostPort(strings.TrimPrefix(view.Application.TargetURL, "http://"))
	require(err)
	n, err := strconv.Atoi(port)
	require(err)
	cfg := edge.Config{ControlURL: m.options.ConsoleURL, CAFile: ca, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{n}}}}
	require(edge.Register(t.Context(), cfg, file))
	a := &agentRuntimeFixture{m: m, build: m.options.Build, cfg: cfg, agent: view.Agent}
	t.Cleanup(func() {
		a.cancel()
		select {
		case <-a.done:
		case <-time.After(5 * time.Second):
			t.Error("edge join")
		}
	})
	a.start(t)
	agent, err := f.s.GetAgent(f.alice, tenant, view.Agent.ID)
	require(err)
	result, err := m.verifyAgent(f.alice, tenant, agent.ID, VerifyInput{agent.Version, 0})
	require(err)
	if result.State != "admitted" {
		t.Fatal(result.Stage, result.Code)
	}
}

func TestSharedBrowser(t *testing.T) {
	if os.Getenv("STARTER_SHARED_BROWSER") != "1" {
		t.Skip("dedicated local Chromium journey")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	require := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.Abs("../../../..")
	require(err)
	bin := filepath.Join(t.TempDir(), "issues")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")
	build.Dir = filepath.Join(root, "examples/tunnel-issues")
	build.Stderr = os.Stderr
	require(build.Run())
	f := setupService(t)
	cert, pem, _ := moduleCertificate(t)
	control := httptest.NewUnstartedServer(nil)
	business := httptest.NewUnstartedServer(nil)
	require(business.Listener.Close())
	business.Listener, err = net.Listen("tcp", "127.0.0.2:0")
	require(err)
	host := business.Listener.Addr().String()
	console := "https://" + control.Listener.Addr().String()
	names := []string{"甲站", "乙站"}
	passwords := []string{}
	profile := &SharedProfile{Adapter: sharedProfile, Build: "issues-v1"}
	entry := EntryDefinition{ID: uuid.NewString(), PublicHost: host, Shared: profile}
	for i, tenant := range []string{"alpha", "beta"} {
		site := createSite(t, f, f.alice, tenant)
		writer, err := randomToken()
		require(err)
		reader, err := randomToken()
		require(err)
		passwords = append(passwords, writer)
		app := exec.CommandContext(ctx, bin)
		app.Env = []string{"ISSUES_CAPTION=" + names[i], "ISSUES_ORIGIN=https://" + host, "ISSUES_WRITER=" + writer, "ISSUES_READER=" + reader}
		out, err := app.StdoutPipe()
		require(err)
		require(app.Start())
		t.Cleanup(func() { _ = app.Process.Kill(); _ = app.Wait() })
		addr, err := bufio.NewReader(out).ReadString('\n')
		require(err)
		profile.Routes = append(profile.Routes, SharedRoute{tenant, site.ID, "http://" + strings.TrimSpace(addr)})
	}
	catalog := EntryCatalog{ConsoleURL: console, Entries: []EntryDefinition{entry}}
	plan, err := PlanEntries(ctx, f.db, catalog)
	require(err)
	_, err = ApplyEntries(ctx, f.db, catalog, plan.SHA256, true)
	require(err)
	p, err := identity.FromContext(f.alice)
	require(err)
	user := "shared.alice"
	password, err := randomToken()
	require(err)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require(err)
	require(f.db.Create(&identitystore.PasswordCredential{AccountID: strings.TrimPrefix(p.Subject, "gva:"), Username: &user, PasswordHash: string(hash), Version: 1, ChangedAt: identitystore.Now()}).Error)
	local := passwordauth.New(f.db, true)
	verify := func(ctx context.Context, ref SessionReference) (identity.Principal, error) {
		authenticated, row, err := local.AuthenticateReference(ctx, ref.Reference)
		if err != nil || ref.Kind != "local" || !row.AbsoluteExpiresAt.Equal(ref.ExpiresAt) {
			return identity.Principal{}, identity.ErrUnauthenticated
		}
		return identity.FromContext(authenticated)
	}
	m, err := NewModule(ctx, f.db, ModuleOptions{ConsoleURL: console, ApplicationHosts: []string{host}, SharedEntryDigests: plan.SharedEntryDigests, Build: testConnectionHello().Info, Verify: verify, Capture: func(context.Context, *http.Request) (SessionReference, error) {
		return SessionReference{}, ErrForbidden
	}})
	require(err)
	t.Cleanup(func() {
		timeout, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		if m.Close(timeout) != nil {
			t.Error("module join")
		}
	})
	f.s = m.service
	handler, err := m.Handler(http.NotFoundHandler())
	require(err)
	for _, srv := range []*httptest.Server{control, business} {
		srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			before := m.pages.dials.Load()
			handler.ServeHTTP(w, r)
			if r.Header.Get("X-Test-Rejected") == "1" && m.pages.dials.Load() != before {
				t.Error("rejected request reached broker dial")
			}
		})
		srv.Config.ConnContext = ConnectionContext
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
		srv.StartTLS()
		t.Cleanup(srv.Close)
	}
	apps := []Application{}
	for i, route := range profile.Routes {
		view, err := f.s.CreateSetup(f.alice, route.Tenant, SetupInput{RequestID: uuid.NewString(), EntryID: entry.ID, Title: names[i], SiteID: route.SiteID, ParentVersion: 1, TargetURL: route.TargetURL})
		require(err)
		sharedEdge(t, f, m, view, pem)
		apps = append(apps, view.Application)
	}
	urls := []string{}
	for i := 0; i < 2; i++ {
		login, err := local.Login(ctx, user, password)
		require(err)
		auth, row, err := local.Authenticate(ctx, login.Token, false)
		require(err)
		for _, app := range apps {
			launch, err := f.s.Launch(auth, app.TenantID, app.ID, app.Version, SessionReference{Kind: row.Kind, Reference: row.TokenHash, ExpiresAt: row.AbsoluteExpiresAt})
			require(err)
			urls = append(urls, launch.EntryURL)
			if i == 1 {
				break
			}
		}
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require(err)
	pin := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	data, err := json.Marshal(map[string]any{"pin": base64.StdEncoding.EncodeToString(pin[:]), "urls": urls, "names": names, "passwords": passwords, "evidence": os.Getenv("STARTER_SHARED_EVIDENCE")})
	require(err)
	browser := exec.CommandContext(ctx, "node", "tests/tunnel/shared-journey.mjs")
	browser.Dir = filepath.Join(root, "web")
	browser.Stdin = bytes.NewReader(data)
	browser.Stderr = os.Stderr
	require(browser.Run())
	if m.pages.dials.Load() < 10 {
		t.Fatal("positive control did not dial")
	}
}
