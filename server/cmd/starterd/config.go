package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

type runtimeConfig struct {
	Server                 config.Server
	DSN, Listen, PublicURL string
	// Driver is "pgsql" (default) or "sqlite", selected by STARTER_DATABASE_DRIVER.
	Driver string
}

// A local socket is an alternative transport, never a TCP host override. Each
// deployment mounts only its own protected socket directory at this path.
const postgresSocketDirectory = "/run/starter/postgresql"

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
func readConfig(env func(string) string) (runtimeConfig, error) {
	var r runtimeConfig
	r.Listen = env("STARTER_LISTEN")
	if r.Listen == "" {
		r.Listen = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(r.Listen)
	if err != nil || port == "" {
		return r, fmt.Errorf("invalid STARTER_LISTEN")
	}
	public, err := tunnel.ConsoleOrigin(env("STARTER_PUBLIC_URL"))
	if err != nil {
		return r, fmt.Errorf("STARTER_PUBLIC_URL must be an absolute origin without trailing slash")
	}
	r.PublicURL = public.String()
	r.Driver = env("STARTER_DATABASE_DRIVER")
	if r.Driver == "" {
		r.Driver = "pgsql"
	}
	if r.Driver != "pgsql" && r.Driver != "sqlite" {
		return r, fmt.Errorf("STARTER_DATABASE_DRIVER must be pgsql or sqlite")
	}
	r.DSN = env("STARTER_DATABASE_DSN")
	test := env("STARTER_LOOPBACK_TEST")
	if test != "" && test != "1" {
		return r, fmt.Errorf("invalid loopback test flag")
	}
	if r.Driver == "sqlite" {
		// SQLite is a single local file: no host, TLS or role checks apply.
		if r.DSN == "" || strings.HasPrefix(r.DSN, "postgres") {
			return r, fmt.Errorf("STARTER_DATABASE_DSN must be a SQLite file path")
		}
		if test == "1" {
			if !loopback(host) || !loopback(public.Hostname()) || public.Scheme != "http" {
				return r, fmt.Errorf("loopback test requires loopback listen/public and HTTP")
			}
		} else if public.Scheme != "https" {
			return r, fmt.Errorf("production requires HTTPS public origin")
		}
	} else {
		db, err := url.Parse(r.DSN)
		if err != nil || (db.Scheme != "postgres" && db.Scheme != "postgresql") || db.Path == "" || db.Fragment != "" {
			return r, fmt.Errorf("STARTER_DATABASE_DSN must be a PostgreSQL URL")
		}
		q, err := url.ParseQuery(db.RawQuery)
		if err != nil {
			return r, fmt.Errorf("invalid database URL query")
		}
		for _, v := range q {
			if len(v) != 1 {
				return r, fmt.Errorf("duplicate database URL option")
			}
		}
		socket := db.Host == "" && q.Get("host") == postgresSocketDirectory && q.Get("sslmode") == "disable"
		if db.Hostname() == "" && !socket {
			return r, fmt.Errorf("database requires a TCP host or the fixed local Unix socket")
		}
		if test == "1" {
			if !loopback(host) || !loopback(public.Hostname()) || !loopback(db.Hostname()) || public.Scheme != "http" || q.Get("sslmode") != "disable" {
				return r, fmt.Errorf("loopback test requires loopback listen/public/database, HTTP and sslmode=disable")
			}
		} else if public.Scheme != "https" {
			return r, fmt.Errorf("production requires HTTPS public origin")
		}
		// libpq overrides may redirect the actual connection outside validated hosts.
		// Certificate files are not managed by Starter; sslmode is left to the deployment.
		for k := range q {
			if socket {
				switch k {
				case "host", "sslmode", "connect_timeout", "application_name":
					continue
				default:
					return r, fmt.Errorf("unapproved local socket database option")
				}
			}
			switch k {
			case "sslmode", "connect_timeout", "application_name":
			default:
				return r, fmt.Errorf("unapproved database URL option")
			}
		}
		q.Set("connect_timeout", "5")
		q.Set("application_name", "starterd")
		db.RawQuery = q.Encode()
		r.DSN = db.String()
	}
	ops := env("STARTER_OBSERVE_TOKEN")
	if len(ops) < 32 || len(ops) > 256 {
		return r, fmt.Errorf("observe secret of 32..256 bytes is required")
	}
	r.Server = config.Server{System: config.System{DbType: r.Driver, RouterPrefix: "/api", DisableAutoMigrate: true}, Starter: config.Starter{Environment: "production", Projects: true, Operations: true, ObserveTokenEnv: "STARTER_OBSERVE_TOKEN", HeaderOnly: true, WebUI: true, Customers: true, Attachments: true, MemberManagement: true, Modules: []string{"workorders"}}}
	r.Server.Starter.RuntimeRole = config.RuntimeRole(env("STARTER_RUNTIME_ROLE"))
	if r.Server.Starter.RuntimeRole == config.Gateway {
		r.Server.Starter.WebUI = false
	}
	if proxies := env("STARTER_TRUSTED_PROXIES"); proxies != "" {
		for _, cidr := range strings.Split(proxies, ",") {
			if _, _, err := net.ParseCIDR(cidr); err != nil {
				return r, fmt.Errorf("trusted proxies must be explicit CIDRs")
			}
			r.Server.Starter.TrustedProxies = append(r.Server.Starter.TrustedProxies, cidr)
		}
	}
	r.Server.Starter.Auth.Mode = env("STARTER_AUTH_MODE")
	if value := env("STARTER_ALLOW_LOCAL_PASSWORD_LOGIN"); value != "" {
		if value != "true" && value != "false" {
			return r, fmt.Errorf("invalid local password login switch")
		}
		enabled := value == "true"
		r.Server.Starter.Auth.AllowLocalPasswordLogin = &enabled
	}
	if file := env("STARTER_OIDC_CONFIG"); file != "" {
		f, err := os.Open(file)
		if err != nil {
			return r, fmt.Errorf("OIDC config unavailable")
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, 32769))
		if err != nil || len(data) > 32768 {
			return r, fmt.Errorf("OIDC config exceeds 32 KiB")
		}
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&r.Server.Starter.OIDC); err != nil {
			return r, fmt.Errorf("invalid OIDC config")
		}
		if dec.Decode(new(any)) != io.EOF {
			return r, fmt.Errorf("invalid OIDC config trailing content")
		}
		r.Server.Starter.OIDC.PublicBaseURL = r.PublicURL + "/api"
	}
	if test != "1" || r.Server.Starter.Auth.EffectiveMode() != "local" {
		r.Server.Starter.OIDC.PublicBaseURL = r.PublicURL + "/api"
	}
	// Normal installations need only the public origin. Release images ship
	// the verified Agent; an unpacked release carries it beside starterd.
	edge := &r.Server.Starter.Tunnel
	edge.ConsoleURL = r.PublicURL
	edge.NoAgentBuild = !agentmeta.Current().Valid()
	edge.AgentCatalogFile = env("STARTER_EDGE_CATALOG")
	if edge.AgentCatalogFile == "" && !edge.NoAgentBuild {
		exe, e := os.Executable()
		if e != nil {
			return r, fmt.Errorf("release path unavailable")
		}
		edge.AgentBundleDirectory = filepath.Dir(exe)
		if exe == "/starterd" {
			edge.AgentBundleDirectory = "/usr/share/starter/agent"
		}
	}
	// Advanced shared examples still require an independent operator pin.
	if pins := env("STARTER_SHARED_ENTRY_DIGESTS"); pins != "" {
		if len(pins) > 32768 || httpinput.Decode([]byte(pins), &edge.SharedEntryDigests) != nil || len(edge.SharedEntryDigests) == 0 {
			return r, fmt.Errorf("invalid shared entry pins")
		}
	}
	if budget := env("STARTER_GATEWAY_ADMISSION_MS"); budget != "" {
		n, e := strconv.Atoi(budget)
		if e != nil || strconv.Itoa(n) != budget || n < 2000 || n > 5000 {
			return r, fmt.Errorf("invalid gateway admission budget")
		}
		edge.GatewayAdmissionMilliseconds = n
	}
	if err = r.Server.ValidateStarter(modules.Names()...); err != nil {
		return r, err
	}
	if r.Server.Starter.Auth.EffectiveMode() != "local" {
		keys := []string{r.Server.Starter.OIDC.ProviderSecretKeyEnv, r.Server.Starter.OIDC.SessionKeyEnv}
		defaults := []string{"STARTER_PROVIDER_SECRET_KEY", "STARTER_SESSION_KEY"}
		var previous []byte
		for i, name := range keys {
			if name == "" {
				name = defaults[i]
			}
			key, decodeErr := base64.StdEncoding.DecodeString(env(name))
			if decodeErr != nil || len(key) != identitystore.EncryptionKeyBytes {
				return r, fmt.Errorf("identity encryption key environment variable %s must contain base64 of %d bytes", name, identitystore.EncryptionKeyBytes)
			}
			if i == 1 && string(previous) == string(key) {
				return r, fmt.Errorf("provider and session encryption keys must differ")
			}
			previous = key
		}
	}
	return r, nil
}
