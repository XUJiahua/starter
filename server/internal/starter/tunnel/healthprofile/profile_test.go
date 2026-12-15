package healthprofile

import "testing"

func TestExplicitHealthProfileKeepsReachabilitySeparate(t *testing.T) {
	profile, err := Normalize(Profile{})
	if err != nil || profile.Method != "HEAD" || profile.Path != "/" {
		t.Fatalf("default profile: %+v %v", profile, err)
	}
	for _, status := range []int{200, 204, 301, 399} {
		if !profile.Accepts(status) {
			t.Fatalf("default expected %d", status)
		}
	}
	for _, status := range []int{0, 100, 199, 400, 401, 503, 600} {
		if profile.Accepts(status) {
			t.Fatalf("response %d must not become healthy by reachability", status)
		}
	}
	exact, err := Normalize(Profile{Method: "GET", Path: "/health/ready", ExpectedStatus: 204})
	if err != nil || !exact.Accepts(204) || exact.Accepts(200) || exact.Accepts(302) {
		t.Fatal("explicit status must not fall back to successful range", err)
	}
	maintenance, err := Normalize(Profile{Method: "HEAD", Path: "/maintenance", ExpectedStatus: 503})
	if err != nil || !maintenance.Accepts(503) || maintenance.Accepts(200) {
		t.Fatal("only explicit configuration may expect a non-success status", err)
	}
}

func TestProfileCannotChooseAnotherTargetOrAmbiguousPath(t *testing.T) {
	for _, path := range []string{
		"https://other.example/", "//other.example/", "health", "/a?next=other", "/a#fragment",
		"/../admin", "/a/./b", "/a/..", "/%2e%2e/admin", "/%252e/admin", "/a%2fb",
		"/a\\b", "/a//b", "/a\r\nHost: other", "/a\x00b", "/contains space", "/\u7a7a",
	} {
		t.Run(path, func(t *testing.T) {
			if _, err := Normalize(Profile{Path: path}); err != ErrProfile {
				t.Fatal("unsafe path accepted", err)
			}
		})
	}
	for _, path := range []string{"/", "/health", "/v1/ready-check", "/status.json", "/a/b/"} {
		if normalized, err := Normalize(Profile{Path: path}); err != nil || normalized.Path != path {
			t.Fatalf("explicit local path refused %q %v", path, err)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE", "CONNECT", "TRACE", "get", "GET\r\n"} {
		if _, err := Normalize(Profile{Method: method}); err != ErrProfile {
			t.Fatal("method accepted", method, err)
		}
	}
	for _, status := range []int{-1, 100, 199, 600, 1000} {
		if _, err := Normalize(Profile{ExpectedStatus: status}); err != ErrProfile {
			t.Fatal("invalid expected status", status, err)
		}
	}
}

func TestProfilePathSizeIsBoundedWithoutTruncation(t *testing.T) {
	path := "/"
	for len(path) < 512 {
		path += "a"
	}
	if normalized, err := Normalize(Profile{Path: path}); err != nil || normalized.Path != path {
		t.Fatal("maximum path must retain exact bytes", err)
	}
	if _, err := Normalize(Profile{Path: path + "a"}); err != ErrProfile {
		t.Fatal("oversize path must be refused, never truncated", err)
	}
}
