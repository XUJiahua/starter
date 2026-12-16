package tunnel

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"net/http"
)

//go:embed issues.js
var issuesScript []byte
var issuesScriptHash = fmt.Sprintf("%x", sha256.Sum256(issuesScript))
var issuesScriptPath = "/_starter/static/" + issuesScriptHash + "/issues.js"

func publicIssuesScript(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" || r.URL.RequestURI() != issuesScriptPath || r.Header.Get("Service-Worker") != "" {
		return false
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; worker-src 'none'")
	_, _ = w.Write(issuesScript)
	return true
}
