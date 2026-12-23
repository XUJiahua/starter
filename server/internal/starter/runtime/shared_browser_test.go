package runtime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"gorm.io/gorm"

	"sync"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/buildmeta"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/XUJiahua/starter/server/internal/starter/webui"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

func sharedEdge(t *testing.T, service *tunnel.Service, actor context.Context, console string, view tunnel.SetupView) int64 {
	t.Helper()
	require := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	require(os.Chmod(dir, 0700))
	tenant := view.Application.TenantID
	mat, err := service.RotateAgent(actor, tenant, view.Agent.ID, view.Agent.Version)
	require(err)
	data, err := json.Marshal(mat)
	require(err)
	file := filepath.Join(dir, "material.json")
	require(os.WriteFile(file, data, 0600))
	_, port, err := net.SplitHostPort(strings.TrimPrefix(view.Application.TargetURL, "http://"))
	require(err)
	n, err := strconv.Atoi(port)
	require(err)
	cfg := edge.Config{ControlURL: console, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{n}}}}
	require(edge.Register(t.Context(), cfg, file))
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	connected := make(chan struct{})
	var once sync.Once
	go func() {
		done <- edge.RunObservedWithBuild(ctx, cfg, agentmeta.Current(), func(event edge.StatusEvent) {
			if event.Status == "connected" {
				once.Do(func() { close(connected) })
			}
		})
	}()
	t.Cleanup(func() {
		stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("edge join")
		}
	})
	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		t.Fatal("edge startup")
	}
	agent, err := service.GetAgent(actor, tenant, view.Agent.ID)
	require(err)
	return agent.Version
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
	f := newAdminFixture(t, false)
	var cancelFault atomic.Bool
	const cancelHook = "shared-browser-one-cancel-audit-failure"
	require(f.db.Callback().Create().Before("gorm:create").Register(cancelHook, func(tx *gorm.DB) {
		if event, ok := tx.Statement.Dest.(*audit.Event); ok && event.Action == "tunnel.pages.cancel" && cancelFault.CompareAndSwap(false, true) {
			tx.AddError(errors.New("synthetic cancellation audit failure"))
		}
	}))
	t.Cleanup(func() { _ = f.db.Callback().Create().Remove(cancelHook) })

	actor := identity.WithPrincipal(ctx, identity.Principal{Subject: f.subject})
	// Test-process compatibility identity only. Release verification uses the
	// signed artifact and never these synthetic linker values.
	oldRev, oldSource, oldID, oldStamp := agentmeta.Revision, agentmeta.SourceHash, agentmeta.BuildID, agentmeta.ReleaseStamp
	t.Cleanup(func() {
		agentmeta.Revision, agentmeta.SourceHash, agentmeta.BuildID, agentmeta.ReleaseStamp = oldRev, oldSource, oldID, oldStamp
	})
	info := agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: uuid.NewString(), GOOS: "linux", GOARCH: "amd64", Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	agentmeta.Revision, agentmeta.SourceHash, agentmeta.BuildID, agentmeta.ReleaseStamp = info.Revision, info.SourceHash, info.BuildID, agentmeta.IdentityStamp(info)
	service := tunnel.NewService(f.db, tunnel.ServiceOptions{})
	cert, pem, _ := testutil.ProcessTrustedCertificate(t)
	control := httptest.NewUnstartedServer(nil)
	business := httptest.NewUnstartedServer(nil)
	require(business.Listener.Close())
	business.Listener, err = net.Listen("tcp", "127.0.0.2:0")
	require(err)
	host := business.Listener.Addr().String()
	console := "https://" + control.Listener.Addr().String()
	names := []string{"甲站", "乙站"}
	passwords := []string{}
	readers := []string{}
	blob, err := os.ReadFile(bin)
	require(err)
	profile := &tunnel.SharedProfile{Adapter: "example-shared-v1", Build: fmt.Sprintf("%x", sha256.Sum256(blob))}
	entry := tunnel.EntryDefinition{ID: uuid.NewString(), PublicHost: host, Shared: profile}
	for i, tenant := range []string{"alpha", "beta"} {
		_, err := testfixture.Bootstrap(ctx, f.db, modules.Catalog(), tenant, []testfixture.MemberInput{{Subject: f.subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{f.subject})
		require(err)
		site, err := service.CreateSite(actor, tenant, tunnel.SiteInput{Title: "站点" + names[i], Enabled: true})
		require(err)
		writer, err := passwordauth.Random()
		require(err)
		reader, err := passwordauth.Random()
		require(err)
		passwords = append(passwords, writer)
		readers = append(readers, reader)
		app := exec.CommandContext(ctx, bin, "serve")
		app.Env = []string{"ISSUES_TENANT=" + tenant, "ISSUES_CAPTION=" + names[i], "ISSUES_ORIGIN=https://" + host, "ISSUES_WRITER=" + writer, "ISSUES_READER=" + reader}
		out, err := app.StdoutPipe()
		require(err)
		require(app.Start())
		t.Cleanup(func() { _ = app.Process.Kill(); _ = app.Wait() })
		addr, err := bufio.NewReader(out).ReadString('\n')
		require(err)
		profile.Routes = append(profile.Routes, tunnel.SharedRoute{Tenant: tenant, SiteID: site.ID, TargetURL: "http://" + strings.TrimSpace(addr)})
	}
	catalog := tunnel.EntryCatalog{ConsoleURL: console, Entries: []tunnel.EntryDefinition{entry}}
	plan, err := tunnel.PlanEntries(ctx, f.db, catalog)
	require(err)
	_, err = tunnel.ApplyEntries(ctx, f.db, catalog, plan.SHA256, true)
	require(err)
	p, err := identity.FromContext(actor)
	require(err)
	user := "shared.alice"
	password, err := passwordauth.Random()
	require(err)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require(err)
	require(f.db.Create(&identitystore.PasswordCredential{AccountID: strings.TrimPrefix(p.Subject, "gva:"), Username: &user, PasswordHash: string(hash), Version: 1, ChangedAt: identitystore.Now()}).Error)
	cfg := f.config
	cfg.System.RouterPrefix = "/api"
	cfg.Starter.Projects = true
	cfg.Starter.Auth.Mode = "local"
	cfg.Starter.Tunnel = config.StarterTunnel{ConsoleURL: console, ApplicationHosts: []string{host}, SharedEntryDigests: plan.SharedEntryDigests}
	oldExample := buildmeta.SharedExampleHash
	t.Cleanup(func() { buildmeta.SharedExampleHash = oldExample })
	buildmeta.SharedExampleHash = strings.Repeat("0", 64)
	_, err = identityadmin.OperatorSetModule(ctx, f.db, "tunnel", true, "shared browser fixture")
	require(err)
	// A recorded enable with a mismatched example fails closed: the console
	// starts, the tunnel stays disabled.
	unexpected, err := NewApplication(f.db, cfg, zap.NewNop())
	require(err)
	if unexpected.toggle.Module() != nil {
		t.Fatal("controller accepted a different example")
	}
	_ = unexpected.Close(ctx)
	buildmeta.SharedExampleHash = profile.Build
	app, err := NewApplication(f.db, cfg, zap.NewNop())
	require(err)
	if app.toggle.Module() == nil {
		t.Fatal("recorded tunnel decision not restored")
	}
	assets, err := webui.Load(os.DirFS(filepath.Join(root, "web/dist")))
	require(err)
	webui.Register(app.Engine, assets)
	service = tunnel.NewService(f.db, tunnel.ServiceOptions{ConsoleURL: console, AllowedHosts: []string{host}, SharedEntryDigests: plan.SharedEntryDigests})
	t.Cleanup(func() {
		timeout, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		if app.Close(timeout) != nil {
			t.Error("module join")
		}
	})
	handler := app.Handler
	for _, srv := range []*httptest.Server{control, business} {
		srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			before := app.toggle.Module().SharedDialCount()
			handler.ServeHTTP(w, r)
			if r.Header.Get("X-Test-Rejected") == "1" && app.toggle.Module().SharedDialCount() != before {
				t.Error("rejected request reached broker dial")
			}
		})
		app.ConfigureServer(srv.Config)
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
		srv.StartTLS()
		t.Cleanup(srv.Close)
	}
	deployments := []map[string]any{}
	for i, route := range profile.Routes {
		view, err := service.CreateSetup(actor, route.Tenant, tunnel.SetupInput{RequestID: uuid.NewString(), EntryID: entry.ID, Title: names[i], SiteID: route.SiteID, ParentVersion: 1, TargetURL: route.TargetURL})
		require(err)
		version := sharedEdge(t, service, actor, console, view)
		deployments = append(deployments, map[string]any{"tenant": route.Tenant, "site": route.SiteID, "agent": view.Agent.ID, "version": version, "application": view.Application.ID, "applicationVersion": view.Application.Version})
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require(err)
	pin := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	data, err := json.Marshal(map[string]any{"cancelAuditFailure": true, "pin": base64.StdEncoding.EncodeToString(pin[:]), "console": console, "origin": "https://" + host, "username": user, "password": password, "deployments": deployments, "names": names, "passwords": passwords, "readers": readers, "ca": string(pem), "evidence": os.Getenv("STARTER_SHARED_EVIDENCE")})
	require(err)
	browser := exec.CommandContext(ctx, "node", "tests/tunnel/shared-journey.mjs")
	browser.Dir = filepath.Join(root, "web")
	browser.Stdin = bytes.NewReader(data)
	browser.Stderr = os.Stderr
	require(browser.Run())
	if app.toggle.Module().SharedDialCount() < 10 {
		t.Fatal("positive control did not dial")
	}
}
