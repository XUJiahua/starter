// Package advanced validates reviewed integration declarations. It never loads
// plugins, executes hooks, registers anonymous routes, or resolves secret values.
package advanced

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
)

const Format = "starter-advanced/v1"

type Entry struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}
type Budget struct {
	Edges                    int   `json:"edges"`
	Streams                  int   `json:"streams"`
	StreamsPerEdge           int   `json:"streamsPerEdge"`
	BodyBytes                int64 `json:"bodyBytes"`
	HeaderBytes              int   `json:"headerBytes"`
	BufferBytesPerStream     int   `json:"bufferBytesPerStream"`
	LeaseSeconds             int   `json:"leaseSeconds"`
	PendingRequests          int   `json:"pendingRequests"`
	AdmissionMilliseconds    int   `json:"admissionMilliseconds"`
	MaxAdmissionMilliseconds int   `json:"maxAdmissionMilliseconds"`
}
type Manifest struct {
	Format       string   `json:"format"`
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	BaseVersion  string   `json:"baseVersion"`
	Dependencies []string `json:"dependencies"`
	Entries      []Entry  `json:"entries"`
	Secrets      []string `json:"secrets"`
	Workers      []string `json:"workers"`
	Budget       Budget   `json:"budget"`
}

// Tunnel is a compiled review boundary, not a generic manifest interpreter.
// Adding a module or changing its integration footprint requires an ordinary PR.
func Tunnel() Manifest {
	return Manifest{
		Format: Format, ID: "tunnel", Version: "1.1.0", BaseVersion: "1.0.0",
		Dependencies: []string{"access", "identitystore", "passwordauth", "oidcauth", "audit"},
		Entries:      []Entry{{"authenticated", "management"}, {"machine", "enroll"}, {"machine", "connect"}, {"virtualhost", "gateway"}},
		Secrets:      []string{},
		Workers:      []string{"leases", "sessions", "status", "health"},
		Budget:       Budget{Edges: 2, Streams: 16, StreamsPerEdge: 8, BodyBytes: 32 << 20, HeaderBytes: 64 << 10, BufferBytesPerStream: 1 << 20, LeaseSeconds: 10, PendingRequests: 16, AdmissionMilliseconds: 2000, MaxAdmissionMilliseconds: 5000},
	}
}

// Decode rejects unknown/duplicate keys, trailing JSON and oversized declarations.
func Decode(r io.Reader) (Manifest, error) {
	b, err := io.ReadAll(io.LimitReader(r, 32769))
	if err != nil || len(b) > 32768 {
		return Manifest{}, errors.New("invalid advanced declaration size")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if err := unique(d); err != nil {
		return Manifest{}, err
	}
	if _, err := d.Token(); err != io.EOF {
		return Manifest{}, errors.New("trailing advanced declaration")
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var m Manifest
	if err = d.Decode(&m); err != nil {
		return Manifest{}, errors.New("invalid advanced declaration")
	}
	return m, nil
}
func unique(d *json.Decoder) error {
	t, e := d.Token()
	if e != nil {
		return errors.New("invalid advanced JSON")
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return e
			}
			s, ok := k.(string)
			if !ok || seen[s] {
				return errors.New("duplicate advanced key")
			}
			seen[s] = true
			if e = unique(d); e != nil {
				return e
			}
		}
	case '[':
		for d.More() {
			if e = unique(d); e != nil {
				return e
			}
		}
	default:
		return errors.New("invalid advanced JSON")
	}
	_, e = d.Token()
	return e
}

var version = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ValidateSet checks the whole set before callers initialize any resources.
// The base version is an explicit compatibility epoch, not a Go version.
func ValidateSet(ms []Manifest, baseVersion string) error {
	seen := map[string]bool{}
	for _, m := range ms {
		if seen[m.ID] {
			return errors.New("duplicate advanced module")
		}
		seen[m.ID] = true
		if m.ID != "tunnel" {
			return errors.New("unknown advanced module")
		}
		if !version.MatchString(m.Version) || !version.MatchString(m.BaseVersion) || m.BaseVersion != baseVersion {
			return errors.New("incompatible advanced version")
		}
		if !reflect.DeepEqual(m, Tunnel()) {
			return fmt.Errorf("unreviewed advanced declaration: %s", m.ID)
		}
	}
	return nil
}
