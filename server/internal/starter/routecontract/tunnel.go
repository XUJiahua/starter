package routecontract

import (
	"errors"
	"net/http"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
)

const TunnelEnrollmentPath = "/api/starter/tunnel/agent/enroll"
const TunnelConnectionPath = "/api/starter/tunnel/agent/connect"
const TunnelCatalogPath = "/api/starter/tunnel/agent/catalog"

// TunnelHosts composes exactly three reviewed machine entries and one application
// virtual-host adapter. It does not relax Validate or grant anonymous routes to
// CRUD modules. Every application request still needs the gateway's live auth.
// The only host boundary is: an application host always reaches the gateway,
// never the console. Unknown authorities cannot reach machine or console routes.
func TunnelHosts(consoleHost string, catalogHosts []string, suffix string, console, enrollment, connection, catalog, gateway http.Handler) (http.Handler, error) {
	if consoleHost == "" || console == nil || enrollment == nil || connection == nil || catalog == nil || gateway == nil || (len(catalogHosts) == 0) == (suffix == "") || len(catalogHosts) > tunneldomain.MaxCatalogHosts {
		return nil, errors.New("invalid tunnel host assembly")
	}
	hosts := map[string]bool{}
	for _, host := range catalogHosts {
		if host == "" || host == consoleHost || hosts[host] || strings.ContainsAny(host, "*/\\?#@ \t\r\n") {
			return nil, errors.New("invalid tunnel host assembly")
		}
		hosts[host] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hosts[r.Host] || tunneldomain.Slug(r.Host, suffix) != "" {
			gateway.ServeHTTP(w, r)
			return
		}
		if r.Host != consoleHost {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case TunnelEnrollmentPath:
			if r.Method != "POST" {
				w.Header().Set("Allow", "POST")
				w.WriteHeader(405)
				return
			}
			enrollment.ServeHTTP(w, r)
		case TunnelConnectionPath:
			if r.Method != "GET" {
				w.Header().Set("Allow", "GET")
				w.WriteHeader(405)
				return
			}
			connection.ServeHTTP(w, r)
		case TunnelCatalogPath:
			if r.Method != "GET" {
				w.Header().Set("Allow", "GET")
				w.WriteHeader(405)
				return
			}
			catalog.ServeHTTP(w, r)
		default:
			console.ServeHTTP(w, r)
		}
	}), nil
}
