package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Actual task-only echo handler. No binary, WSS or browser acceptance here.
func TestEchoHealthSequenceIsBoundedPerInstanceAndOnlyCountsFixedReads(t *testing.T) {
	a, b := echo("a"), echo("b")
	request := func(h http.Handler, method, path string) int {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code
	}
	for _, bad := range []struct {
		method, path string
		status       int
	}{
		{"POST", "/health-sequence", http.StatusMethodNotAllowed},
		{"GET", "/health-sequence?step=4", http.StatusBadRequest},
		{"HEAD", "/health-sequence?", http.StatusBadRequest},
	} {
		if got := request(a, bad.method, bad.path); got != bad.status {
			t.Fatalf("invalid input got %d want %d", got, bad.status)
		}
	}
	for i, method := range []string{"HEAD", "GET", "HEAD", "GET", "HEAD", "GET"} {
		want := http.StatusOK
		if i < 3 {
			want = http.StatusServiceUnavailable
		}
		if got := request(a, method, "/health-sequence"); got != want {
			t.Fatalf("request %d got %d want %d", i, got, want)
		}
	}
	if got := request(b, "HEAD", "/health-sequence"); got != http.StatusServiceUnavailable {
		t.Fatalf("independent instance got %d", got)
	}
}
