//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"golang.org/x/sys/unix"
)

const ttyAgent = "11111111-1111-4111-8111-111111111111"

func TestRegistrationTerminal(t *testing.T) {
	if os.Getenv("STARTER_REGISTRATION_TTY_CHILD") == "1" {
		// Use the command's real argv and signal path in an isolated session.
		os.Args = os.Args[2:]
		main()
		return
	}
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.RequestURI() != "/api/starter/tunnel/agent/enroll" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected registration request")
			w.WriteHeader(400)
			return
		}
		var body map[string]any
		if json.NewDecoder(io.LimitReader(r.Body, 8193)).Decode(&body) != nil || len(body) != 4 || body["agentId"] != ttyAgent || body["token"] != strings.Repeat("A", 43) {
			t.Error("invalid registration binding")
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"agentId": ttyAgent, "generation": 2, "secret": strings.Repeat("s", 43)})
	}))
	certificate, pem, _ := testutil.TunnelCertificate(t)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	defer server.Close()
	root := t.TempDir()
	ca := filepath.Join(root, "root.pem")
	dir := filepath.Join(root, "starteredge", ttyAgent)
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(ca, pem, 0600) != nil {
		t.Fatal("private terminal fixture unavailable")
	}
	cfg := edge.Config{AgentID: ttyAgent, ControlURL: server.URL, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []edge.Rule{{Host: "127.0.0.1", Ports: []int{8080}, CIDR: "127.0.0.1/32"}}}
	raw, _ := json.Marshal(cfg)
	if os.WriteFile(filepath.Join(dir, "edge.json"), raw, 0600) != nil {
		t.Fatal("private configuration unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"interrupt", "oversize", "success"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			master, e := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
			if e != nil {
				t.Fatal("PTY unavailable")
			}
			defer master.Close()
			fd := int(master.Fd())
			n, e := unix.IoctlGetInt(fd, unix.TIOCGPTN)
			if e != nil || unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0) != nil {
				t.Fatal("PTY setup failed")
			}
			slave, e := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
			if e != nil {
				t.Fatal(e)
			}
			defer slave.Close()
			initial, e := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
			if e != nil || initial.Lflag&unix.ECHO == 0 {
				t.Fatal("PTY not initially echoing")
			}
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestRegistrationTerminal$", "--", "register", "-instance", ttyAgent, "-control-origin", server.URL)
			cmd.Env = []string{"XDG_CONFIG_HOME=" + root, "SSL_CERT_FILE=" + ca, "STARTER_REGISTRATION_TTY_CHILD=1"}
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
			cmd.Stdin = slave
			var output bytes.Buffer
			cmd.Stdout, cmd.Stderr = &output, &output
			if cmd.Start() != nil {
				t.Fatal("terminal child unavailable")
			}
			defer func() {
				if cmd.ProcessState == nil {
					cancel()
					cmd.Wait()
				}
			}()
			var text bytes.Buffer
			read := func(timeout int) bool {
				ready, e := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, timeout)
				if e != nil || ready != 1 {
					return false
				}
				b := make([]byte, 4096)
				count, e := unix.Read(fd, b)
				if e != nil || count < 1 {
					return false
				}
				text.Write(b[:count])
				return true
			}
			for !strings.Contains(text.String(), "Registration code:") && read(2000) {
			}
			if !strings.Contains(text.String(), ttyAgent) || !strings.Contains(text.String(), server.URL) {
				t.Fatal("terminal identity prompt missing")
			}
			hidden, e := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
			if e != nil || hidden.Lflag&unix.ECHO != 0 {
				t.Fatal("code would echo")
			}
			data, _ := json.Marshal(edge.Registration{AgentID: ttyAgent, SiteID: "22222222-2222-4222-8222-222222222222", TenantID: "alpha", ControlOrigin: server.URL, Version: 2, Generation: 2, Token: strings.Repeat("A", 43), ExpiresAt: time.Now().Add(time.Minute)})
			line := "se1." + base64.RawURLEncoding.EncodeToString(data)
			if mode == "oversize" {
				line += strings.Repeat("x", edge.MaxCodeBytes)
			}
			if mode == "interrupt" {
				line += "\x03"
			} else {
				line += "\r\n"
			}
			if _, e = io.WriteString(master, line); e != nil {
				t.Fatal("terminal input failed")
			}
			e = cmd.Wait()
			if ctx.Err() != nil || (e == nil) != (mode == "success") {
				t.Fatal("unexpected exit from terminal registration")
			}
			for read(0) {
			}
			restored, e := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
			if e != nil || restored.Lflag != initial.Lflag {
				t.Fatal("terminal state not restored")
			}
			logged := text.String() + output.String()
			if strings.Contains(logged, "se1.") || strings.Contains(logged, strings.Repeat("s", 43)) || strings.Contains(logged, strings.Repeat("A", 43)) {
				t.Fatal("terminal leaked registration input or credential")
			}
			if mode == "success" {
				b, e := os.ReadFile(cfg.CredentialFile)
				stored, parseErr := edge.ParseCredential(b, ttyAgent, server.URL)
				if e != nil || parseErr != nil || stored.Generation != 2 || calls.Load() != 1 || !strings.Contains(logged, "registered") {
					t.Fatal("valid code not stored exactly once")
				}
			} else if calls.Load() != 0 {
				t.Fatal("cancelled input reached the network")
			}
		})
	}
}

func TestPrivatePipeBoundsAndCancel(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err = readLine(ctx, r, false); err == nil || ctx.Err() == nil {
		t.Fatal("unclosed input ignored deadline")
	}
	if _, err = w.WriteString("first\nsecond\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if _, err = readLine(t.Context(), r, false); err == nil {
		t.Fatal("multiple input lines accepted")
	}
}
