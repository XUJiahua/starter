package routecontract

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTunnelHostAssemblyDoesNotRelaxBusinessRoutes(t *testing.T) {
	status := func(code int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) })
	}
	handler, e := TunnelHosts("console.example", []string{"edge.example"}, "", status(200), status(201), status(202), status(204), status(203))
	if e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		host, method, path string
		status             int
	}{{"console.example", "GET", TunnelCatalogPath, 204}, {"console.example", "POST", TunnelCatalogPath, 405}, {"edge.example", "GET", TunnelCatalogPath, 203}, {"console.example", "GET", "/api/starter/me", 200}, {"console.example", "POST", TunnelEnrollmentPath, 201}, {"console.example", "GET", TunnelConnectionPath, 202}, {"console.example", "GET", TunnelEnrollmentPath, 405}, {"edge.example", "POST", TunnelEnrollmentPath, 203}, {"other.example", "GET", "/", 404}, {"other.example", "GET", TunnelCatalogPath, 404}} {
		r := httptest.NewRequest(test.method, test.path, nil)
		r.Host = test.host
		r.Header.Set("Forwarded", "host=edge.example")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatal("host/entry boundary failed")
		}
	}
	for _, path := range []string{TunnelConnectionPath, TunnelCatalogPath} {
		if e = Validate([]Route{{Method: "GET", Path: path, Handler: func(c *gin.Context) {}}}); e == nil {
			t.Fatal("advanced assembly widened CRUD entry contract")
		}
	}
}
