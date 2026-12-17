// Package healthprofile defines only the finite, credential-free HTTP health
// request contract. It cannot dial targets, authorize jobs or store samples.
package healthprofile

import (
	"errors"
	"strings"
)

var ErrProfile = errors.New("invalid health profile")

type Profile struct {
	Method         string
	Path           string
	ExpectedStatus int // Zero selects the explicit default range 200–399.
}

// Normalize never repairs an ambiguous path. The narrow first profile supports
// literal ASCII paths only; percent escapes, queries and alternate origins are
// deliberately unsupported instead of being decoded or normalized differently
// by a target, Agent, URL helper or reverse proxy.
func Normalize(p Profile) (Profile, error) {
	if p.Method == "" {
		p.Method = "HEAD"
	}
	if p.Path == "" {
		p.Path = "/"
	}
	if p.Method != "HEAD" && p.Method != "GET" || len(p.Path) > 512 || p.Path[0] != '/' || strings.Contains(p.Path, "//") || strings.ContainsAny(p.Path, "\\%?#") || p.ExpectedStatus != 0 && (p.ExpectedStatus < 200 || p.ExpectedStatus > 599) {
		return Profile{}, ErrProfile
	}
	for _, b := range []byte(p.Path) {
		if b < 0x21 || b > 0x7e {
			return Profile{}, ErrProfile
		}
	}
	for _, segment := range strings.Split(p.Path, "/") {
		if segment == "." || segment == ".." {
			return Profile{}, ErrProfile
		}
	}
	return p, nil
}

// Accepts evaluates a received final response, not connection reachability.
// A caller must separately establish that the response came from the current
// authorized target and that its profile/security revisions remain current.
func (p Profile) Accepts(status int) bool {
	if _, err := Normalize(p); err != nil || status < 200 || status > 599 {
		return false
	}
	if p.ExpectedStatus != 0 {
		return p.ExpectedStatus == status
	}
	return status <= 399
}
