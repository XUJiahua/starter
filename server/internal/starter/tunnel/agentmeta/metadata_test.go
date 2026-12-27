package agentmeta

import (
	"encoding/base64"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

func TestCompiledCurrentRequiresMatchingStampAndActualRuntimePlatform(t *testing.T) {
	oldRevision, oldSource, oldBuild, oldStamp := Revision, SourceHash, BuildID, ReleaseStamp
	defer func() { Revision, SourceHash, BuildID, ReleaseStamp = oldRevision, oldSource, oldBuild, oldStamp }()
	i := fixtureInfo()
	i.GOOS = runtime.GOOS
	i.GOARCH = runtime.GOARCH
	Revision, SourceHash, BuildID = i.Revision, i.SourceHash, i.BuildID
	ReleaseStamp = IdentityStamp(i)
	if i.Valid() && Current() != i {
		t.Fatal("matching runtime identity rejected")
	}
	if !i.Valid() && Current().Valid() {
		t.Fatal("unsupported actual runtime admitted")
	}
	SourceHash = strings.Repeat("d", 64)
	if Current().Valid() {
		t.Fatal("changed original field ignored by stamp")
	}
	SourceHash = i.SourceHash
	wrong := i
	wrong.GOOS = "not-the-running-platform"
	ReleaseStamp = IdentityStamp(wrong)
	if Current().Valid() {
		t.Fatal("stamp selected runtime platform")
	}
	ReleaseStamp = ""
	if Current().Valid() {
		t.Fatal("unmarked binary admitted")
	}
	Revision = "development"
	i.Revision = Revision
	ReleaseStamp = IdentityStamp(i)
	if Current().Revision != "" {
		t.Fatal("matching stamp bypassed original identity format")
	}
}

func TestSnapshotIdentityRejectsAllAmbiguousCompleteMarkers(t *testing.T) {
	i := fixtureInfo()
	stamp := IdentityStamp(i)
	other := i
	other.SourceHash = strings.Repeat("c", 64)
	if !SnapshotIdentity([]byte("prefix "+stamp+" suffix"), i) {
		t.Fatal("complete identity rejected")
	}
	for _, data := range []string{"", stamp[:len(stamp)-1], IdentityStamp(other), stamp + stamp, stamp + IdentityStamp(other), "STARTER-EDGE-ARTIFACT-IDENTITY/v1:"} {
		if SnapshotIdentity([]byte(data), i) {
			t.Fatal("missing/truncated/wrong/ambiguous identity accepted")
		}
	}
}

func fixtureInfo() Info {
	return Info{strings.Repeat("a", 40), strings.Repeat("b", 64), "11111111-1111-4111-8111-111111111111", "linux", runtime.GOARCH, Protocol, Capability}
}

func TestIdentityStampV1HasFixedFieldOrderAndEncoding(t *testing.T) {
	want := map[string]string{
		"amd64": "STARTER-EDGE-ARTIFACT-IDENTITY/v1:db84e28a10f73fba191f255595ed44e2168bfedc18382c85cbaaae27b812f86a:END-STARTER-EDGE-ARTIFACT",
		"arm64": "STARTER-EDGE-ARTIFACT-IDENTITY/v1:9e08b08820e6996734e744f2f1def3ba46826e0b9690c85aa84afb4ccd119022:END-STARTER-EDGE-ARTIFACT",
	}[runtime.GOARCH]
	legacy := fixtureInfo()
	legacy.Capability = "starter-edge-admission/1"
	legacy.Protocol = "starter-tunnel/1" // Stamp format is independent of the wire profile.
	if IdentityStamp(legacy) != want {
		t.Fatal("v1 encoding changed without an explicit format change")
	}
}

func TestHandshakeBindsExactBuildConfigAndActualAck(t *testing.T) {
	h := Hello{fixtureInfo(), strings.Repeat("c", 64)}
	value, err := h.HeaderValue()
	if err != nil {
		t.Fatal(err)
	}
	headers := http.Header{HelloHeader: []string{value}}
	got, err := ReadHello(headers, h.Info)
	if err != nil || got != h {
		t.Fatal("valid hello rejected")
	}
	want := h.Info
	want.BuildID = "22222222-2222-4222-8222-222222222222"
	if _, err = ReadHello(headers, want); err == nil {
		t.Fatal("other build accepted")
	}
	a := Ack{h, "33333333-3333-4333-8333-333333333333"}
	ack, err := a.HeaderValue()
	if err != nil {
		t.Fatal(err)
	}
	response := http.Header{AckHeader: []string{ack}}
	if got, err := ReadAck(response, h); err != nil || got != a {
		t.Fatal("actual ACK rejected")
	}
	h.ConfigHash = strings.Repeat("d", 64)
	if _, err := ReadAck(response, h); err == nil {
		t.Fatal("ACK for another config accepted")
	}
	if _, err := ReadAck(http.Header{}, h); err == nil {
		t.Fatal("old controller without ACK accepted")
	}
}

func TestHandshakeRejectsAmbiguityAndUnsupportedClaims(t *testing.T) {
	h := Hello{fixtureInfo(), strings.Repeat("c", 64)}
	value, _ := h.HeaderValue()
	for name, values := range map[string][]string{
		"missing": nil, "duplicate": {value, value}, "oversized": {strings.Repeat("A", MaxHeader+1)},
		"invalid_base64": {"!"}, "unknown_field": {base64.RawURLEncoding.EncodeToString([]byte(`{"other":1}`))},
		"duplicate_json": {base64.RawURLEncoding.EncodeToString([]byte(`{"revision":"a","revision":"b"}`))},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadHello(http.Header{HelloHeader: values}, h.Info); err == nil {
				t.Fatal("ambiguous metadata accepted")
			}
		})
	}
	for name, edit := range map[string]func(*Info){
		"development":       func(i *Info) { i.Revision = "development" },
		"uppercase":         func(i *Info) { i.SourceHash = strings.Repeat("A", 64) },
		"nil_build":         func(i *Info) { i.BuildID = "00000000-0000-0000-0000-000000000000" },
		"other_native_arch": func(i *Info) { i.GOARCH = map[string]string{"amd64": "arm64", "arm64": "amd64"}[runtime.GOARCH] },
		"unsupported_arch":  func(i *Info) { i.GOARCH = "s390x" },
		"compiled_only":     func(i *Info) { i.GOOS = "darwin" },
		"old_capability":    func(i *Info) { i.Capability = "" },
	} {
		t.Run(name, func(t *testing.T) {
			i := fixtureInfo()
			edit(&i)
			if i.Valid() {
				t.Fatal("unsupported claim accepted")
			}
		})
	}
}

func TestIdentityStampWire2AndNoLegacyAdmission(t *testing.T) {
	want := map[string]string{
		"amd64": "STARTER-EDGE-ARTIFACT-IDENTITY/v1:a382a7bb4bc2e3f78d6378bbb9b7ca039a6b82dd6db3421636ecdbd229f130cf:END-STARTER-EDGE-ARTIFACT",
		"arm64": "STARTER-EDGE-ARTIFACT-IDENTITY/v1:863c29931319dd79638d686843b4674df3caf21f0a6656abe947a3504a5cc281:END-STARTER-EDGE-ARTIFACT",
	}[runtime.GOARCH]
	current := fixtureInfo()
	if !current.Valid() || IdentityStamp(current) != want {
		t.Fatal("wire2 identity not bound to release marker")
	}
	legacy := current
	legacy.Capability = "starter-edge-admission/1"
	if legacy.Valid() {
		t.Fatal("missing scope capability accepted")
	}
	for _, protocol := range []string{"starter-tunnel/1", "starter-tunnel/3"} {
		incompatible := current
		incompatible.Protocol = protocol
		if incompatible.Valid() {
			t.Fatal("incompatible wire metadata accepted")
		}
	}
}
