// Package agentmeta defines the fixed, bounded admission handshake. Its build
// claims are compatibility declarations, not remote host attestation.
package agentmeta

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/google/uuid"
)

const (
	Protocol    = "starter-tunnel/2"
	Capability  = "starter-edge-admission/1"
	HelloHeader = "X-Starter-Edge-Metadata"
	AckHeader   = "X-Starter-Edge-Acknowledgment"
	MaxHeader   = 2048
)

// Set only by the release builder; an ordinary unmarked development binary is
// not an approved downloadable release and cannot negotiate admission.
var Revision, SourceHash, BuildID, ReleaseStamp string

var ErrMetadata = errors.New("agent build or admission handshake incompatible")

type Info struct {
	Revision   string `json:"revision"`
	SourceHash string `json:"sourceHash"`
	BuildID    string `json:"buildId"`
	GOOS       string `json:"goos"`
	GOARCH     string `json:"goarch"`
	Protocol   string `json:"protocol"`
	Capability string `json:"capability"`
}

func Current() Info {
	i := Info{Revision, SourceHash, BuildID, runtime.GOOS, runtime.GOARCH, Protocol, Capability}
	if !i.Valid() || ReleaseStamp != IdentityStamp(i) {
		return Info{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Protocol: Protocol, Capability: Capability}
	}
	return i
}

// IdentityStamp survives -trimpath, which deliberately removes -ldflags from
// Go build settings. This bounded release declaration binds the compiled
// Current identity as well as the downloadable immutable snapshot. It is not
// a signature, execution proof or hardware attestation.
func IdentityStamp(i Info) string {
	b, _ := json.Marshal(i)
	h := sha256.Sum256(b)
	return "STARTER-EDGE-ARTIFACT-IDENTITY/v1:" + hex.EncodeToString(h[:]) + ":END-STARTER-EDGE-ARTIFACT"
}

// SnapshotIdentity inspects complete bounded markers in already verified bytes.
// Constants that merely contain the prefix are not declarations. Multiple full
// declarations, even for different identities, are ambiguous and fail closed.
func SnapshotIdentity(data []byte, want Info) bool {
	const prefix = "STARTER-EDGE-ARTIFACT-IDENTITY/v1:"
	const suffix = ":END-STARTER-EDGE-ARTIFACT"
	expected := IdentityStamp(want)
	count := 0
	for remaining := data; len(remaining) > 0; {
		i := bytes.Index(remaining, []byte(prefix))
		if i < 0 {
			break
		}
		remaining = remaining[i:]
		n := len(prefix) + 64 + len(suffix)
		if len(remaining) >= n && string(remaining[len(prefix)+64:n]) == suffix && Digest(string(remaining[len(prefix):len(prefix)+64]), 32) {
			count++
			if count != 1 || string(remaining[:n]) != expected {
				return false
			}
		}
		remaining = remaining[len(prefix):]
	}
	return count == 1
}

func Digest(s string, n int) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == n && s == strings.ToLower(s)
}

func CanonicalUUID(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u != uuid.Nil && u.String() == s
}

// A release carries one native Agent. Bind all active and previous slots to
// the controller's architecture, including records inspected before execution.
func (i Info) Valid() bool {
	return Digest(i.Revision, 20) && Digest(i.SourceHash, 32) && CanonicalUUID(i.BuildID) &&
		i.GOOS == "linux" && i.GOARCH == runtime.GOARCH && (i.GOARCH == "amd64" || i.GOARCH == "arm64") &&
		i.Protocol == Protocol && i.Capability == Capability
}

type Hello struct {
	Info
	ConfigHash string `json:"configHash"`
}

func (h Hello) Valid() bool { return h.Info.Valid() && Digest(h.ConfigHash, 32) }

// Compatible compares one exact approved Info; trusted catalogue selection
// belongs to Module and never broadens this predicate. ConfigHash is approved
// separately by a human; it never grants identity, a target or a permission.
func (h Hello) Compatible(want Info) bool { return h.Valid() && want.Valid() && h.Info == want }

type Ack struct {
	Hello
	Nonce string `json:"nonce"`
}

func (a Ack) Valid() bool { return a.Hello.Valid() && CanonicalUUID(a.Nonce) }

func (h Hello) HeaderValue() (string, error) {
	if !h.Valid() {
		return "", ErrMetadata
	}
	return encode(h)
}

func (a Ack) HeaderValue() (string, error) {
	if !a.Valid() {
		return "", ErrMetadata
	}
	return encode(a)
}

func encode(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil || base64.RawURLEncoding.EncodedLen(len(b)) > MaxHeader {
		return "", ErrMetadata
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func decode(h http.Header, key string, out any) error {
	values := h.Values(key)
	if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > MaxHeader {
		return ErrMetadata
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(values[0])
	if err != nil || httpinput.Decode(b, out) != nil {
		return ErrMetadata
	}
	return nil
}

func ReadHello(headers http.Header, want Info) (Hello, error) {
	var h Hello
	if decode(headers, HelloHeader, &h) != nil || !h.Compatible(want) {
		return Hello{}, ErrMetadata
	}
	return h, nil
}

// ReadAck must run on the actual verified HTTPS 101 response, before starting
// the transport. A preceding compatibility GET would leave a TOCTOU gap.
func ReadAck(headers http.Header, sent Hello) (Ack, error) {
	var a Ack
	if decode(headers, AckHeader, &a) != nil || !a.Valid() || a.Hello != sent {
		return Ack{}, ErrMetadata
	}
	return a, nil
}
