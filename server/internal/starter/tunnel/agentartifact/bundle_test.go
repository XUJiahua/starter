//go:build linux

package agentartifact

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

func TestBundleUsesOneVerifiedImmutableSnapshotOfActualGoExecutable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	info := agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	binary := filepath.Join(dir, binaryName)
	// One actual native artifact for all cases. Synthetic metadata tests binding;
	// final release Source/Build and native service acceptance are separate.
	formatter := exec.Command("go", "run", "github.com/XUJiahua/starter/server/cmd/starterctl", "agent-build-stamp", "-revision", info.Revision, "-source-hash", info.SourceHash, "-build-id", info.BuildID)
	formatted, err := formatter.Output()
	if err != nil || strings.TrimSpace(string(formatted)) != agentmeta.IdentityStamp(info) {
		t.Fatal("actual builder formatter drifted from canonical Info encoding")
	}
	flags := "-s -w -buildid= -X " + metadataPackage + ".Revision=" + info.Revision + " -X " + metadataPackage + ".SourceHash=" + info.SourceHash + " -X " + metadataPackage + ".BuildID=" + info.BuildID + " -X " + metadataPackage + ".ReleaseStamp=" + strings.TrimSpace(string(formatted))
	command := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags="+flags, "-o", binary, commandPackage)
	command.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0")
	if err := command.Run(); err != nil {
		t.Fatal("owned native artifact preparation failed")
	}
	if err := os.Chmod(binary, 0755); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(binary)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > MaxSize {
		t.Fatal("native executable exceeds unchanged 16MiB artifact bound")
	}
	file, err := os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		t.Fatal(err)
	}
	file.Close()
	d := Descriptor{Format: "starter-edge-artifact/v1", Filename: binaryName, Info: info, GoVersion: runtime.Version(), Size: st.Size(), SHA256: hex.EncodeToString(h.Sum(nil))}
	writeDescriptor := func(d Descriptor) {
		t.Helper()
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, manifestName), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeDescriptor(d)
	opened, err := os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	selfSnapshot, err := FromExecutable(opened, info, d.SHA256)
	opened.Close()
	if err != nil || selfSnapshot.Descriptor() != d {
		t.Fatal("installer self snapshot drifted from release descriptor")
	}
	opened, err = os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	_, badDigestErr := FromExecutable(opened, info, strings.Repeat("0", 64))
	opened.Close()
	if badDigestErr == nil {
		t.Fatal("installer ignored operator-approved binary SHA")
	}
	frozen, err := Load(dir, info)
	if err != nil {
		t.Fatal("valid native artifact rejected")
	}
	versionCommand := exec.Command(binary, "version")
	output, err := versionCommand.Output()
	if err != nil {
		t.Fatal("approved owned native fixture version command failed")
	}
	var version struct {
		Command string `json:"command"`
		agentmeta.Info
	}
	if json.Unmarshal(output, &version) != nil || version.Command != "starteredge" || version.Info != info {
		t.Fatal("builder to compiled Current to static inspector identity drift")
	}
	for name, edit := range map[string]func(*Descriptor){
		"path_traversal": func(v *Descriptor) { v.Filename = "../starteredge" },
		"wrong_build":    func(v *Descriptor) { v.Info.BuildID = "22222222-2222-4222-8222-222222222222" },
		"declared_platform": func(v *Descriptor) {
			v.Info.GOARCH = map[string]string{"arm64": "amd64", "amd64": "arm64"}[runtime.GOARCH]
		},
		"oversize":           func(v *Descriptor) { v.Size = MaxSize + 1 },
		"wrong_size":         func(v *Descriptor) { v.Size++ },
		"wrong_digest":       func(v *Descriptor) { v.SHA256 = strings.Repeat("0", 64) },
		"wrong_go_toolchain": func(v *Descriptor) { v.GoVersion = "go1.0" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := d
			edit(&bad)
			writeDescriptor(bad)
			if _, err := Load(dir, info); err == nil {
				t.Fatal("unapproved descriptor accepted")
			}
		})
	}
	writeDescriptor(d)
	// An old release cannot impersonate this control build just by supplying a
	// new sidecar. The actual executable's Go build settings must agree too.
	other := info
	other.SourceHash = strings.Repeat("c", 64)
	bad := d
	bad.Info = other
	writeDescriptor(bad)
	if _, err = Load(dir, other); err == nil {
		t.Fatal("old executable with replaced sidecar accepted")
	}
	writeDescriptor(d)
	if err = os.Rename(binary, binary+".original"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(binary+".original", binary); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(dir, info); err == nil {
		t.Fatal("symlink executable accepted")
	}
	if err = os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(binary+".original", binary); err != nil {
		t.Fatal(err)
	}
	stamp := agentmeta.IdentityStamp(info)
	stampOffset := bytes.Index(frozen.data, []byte(stamp))
	if stampOffset < 0 {
		t.Fatal("fixture has no full compiled marker")
	}
	restore := func() {
		t.Helper()
		f, err := os.OpenFile(binary, os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(f, frozen.Open())
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatal("owned native fixture restore failed")
		}
		writeDescriptor(d)
	}
	for _, kind := range []string{"missing_marker", "wrong_marker", "duplicate_marker", "other_duplicate_marker"} {
		t.Run(kind, func(t *testing.T) {
			f, err := os.OpenFile(binary, os.O_RDWR, 0755)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "missing_marker":
				_, err = f.WriteAt([]byte("!"), int64(stampOffset))
			case "wrong_marker":
				_, err = f.WriteAt([]byte(agentmeta.IdentityStamp(other)), int64(stampOffset))
			case "duplicate_marker":
				_, err = f.WriteAt([]byte(stamp), d.Size)
			case "other_duplicate_marker":
				_, err = f.WriteAt([]byte(agentmeta.IdentityStamp(other)), d.Size)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			sum := sha256.New()
			size, err := io.Copy(sum, f)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			changed := d
			changed.Size = size
			changed.SHA256 = hex.EncodeToString(sum.Sum(nil))
			writeDescriptor(changed)
			if _, err = Load(dir, info); err == nil {
				t.Fatal("actual ELF/Go binary with missing/ambiguous/incorrect full stamp accepted")
			}
			restore()
		})
	}
	// Mutate the SAME source inode after loading. Every subsequent download
	// remains the verified snapshot, including independent concurrent readers.
	if err = os.WriteFile(binary, []byte("mutated same inode"), 0700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		reader := frozen.Open()
		sum := sha256.New()
		n, err := io.Copy(sum, reader)
		if err != nil || n != d.Size || hex.EncodeToString(sum.Sum(nil)) != d.SHA256 {
			t.Fatal("download read mutable source or reader cursor was shared")
		}
		encoded, size := frozen.Gzip()
		if encoded == nil || size <= 0 || size >= d.Size {
			t.Fatal("fixed executable lacks a smaller immutable representation")
		}
		decoded, err := gzip.NewReader(encoded)
		if err != nil {
			t.Fatal("fixed compressed snapshot is unreadable")
		}
		sum.Reset()
		n, err = io.Copy(sum, decoded)
		closeErr := decoded.Close()
		if err != nil || closeErr != nil || n != d.Size || hex.EncodeToString(sum.Sum(nil)) != d.SHA256 {
			t.Fatal("compressed reader followed mutated source or shared another cursor")
		}
	}
	if _, err = Load(dir, info); err == nil {
		t.Fatal("new load ignored source mutation")
	}
	if frozen.Descriptor() != d {
		t.Fatal("immutable descriptor changed")
	}
}
