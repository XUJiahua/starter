// Package agentartifact freezes one approved Linux agent executable. Requests
// cannot choose a URL, filename, platform, release or mutable source inode.
package agentartifact

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/XUJiahua/starter/server/internal/starter/httpencoding"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

const MaxSize int64 = 16 << 20
const binaryName = "starteredge"
const manifestName = "starteredge-artifact.json"
const metadataPackage = "github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
const commandPackage = "github.com/XUJiahua/starter/server/cmd/starteredge"

var ErrArtifact = errors.New("approved agent artifact unavailable")

type Descriptor struct {
	Format    string         `json:"format"`
	Filename  string         `json:"filename"`
	Info      agentmeta.Info `json:"info"`
	GoVersion string         `json:"goVersion"`
	Size      int64          `json:"size"`
	SHA256    string         `json:"sha256"`
}

type Bundle struct {
	descriptor Descriptor
	data       []byte
	compressed []byte // one smaller, immutable representation of the verified executable
}

func (b *Bundle) Descriptor() Descriptor { return b.descriptor }

// A new small reader refers to the SAME private immutable byte slice. No full
// executable copy, mutable fd or writable alias escapes the Bundle.
func (b *Bundle) Open() io.ReadSeeker { return bytes.NewReader(b.data) }

// Gzip returns another small reader, never a full copy or writable alias. All
// compression happens during construction after byte/identity validation, so a
// request cannot add compression work or an unbounded allocation to its budget.
// The canonical descriptor still describes the decoded executable.
func (b *Bundle) Gzip() (io.ReadSeeker, int64) {
	if b.compressed == nil {
		return nil, 0
	}
	return bytes.NewReader(b.compressed), int64(len(b.compressed))
}

func newBundle(d Descriptor, data []byte) *Bundle {
	return &Bundle{descriptor: d, data: data, compressed: httpencoding.Gzip(data)}
}

func openBundleRoot(directory string) (*os.Root, error) {
	if !filepath.IsAbs(directory) {
		return nil, ErrArtifact
	}
	if filepath.Clean(directory) != directory {
		return nil, ErrArtifact
	}
	real, err := filepath.EvalSymlinks(directory)
	if err != nil || real != directory {
		return nil, ErrArtifact
	}
	st, err := os.Lstat(directory)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0022 != 0 {
		return nil, ErrArtifact
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, ErrArtifact
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(st, opened) {
		root.Close()
		return nil, ErrArtifact
	}
	return root, nil
}

func readFixed(root *os.Root, name string, size int64) ([]byte, error) {
	f, err := openNoFollow(root, name)
	if err != nil {
		return nil, ErrArtifact
	}
	defer f.Close()
	return readOpened(f, size)
}

func readOpened(f *os.File, size int64) ([]byte, error) {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() != size {
		return nil, ErrArtifact
	}
	b := make([]byte, int(size)) // exact capacity, including at the 16MiB ceiling
	if _, err = io.ReadFull(f, b); err != nil {
		return nil, ErrArtifact
	}
	var extra [1]byte
	if n, err := f.Read(extra[:]); n != 0 || err != io.EOF {
		return nil, ErrArtifact
	}
	return b, nil
}

// FromExecutable is for explicit local installation or inactive layout adoption.
// The helper verifies the owned executable and supplies its approved identity/SHA;
// it never executes a candidate to inspect it. HTTP downloads use Load exclusively.
func FromExecutable(file *os.File, want agentmeta.Info, expectedSHA string) (*Bundle, error) {
	if file == nil || !want.Valid() || !agentmeta.Digest(expectedSHA, 32) {
		return nil, ErrArtifact
	}
	st, err := file.Stat()
	if err != nil || st.Size() < 1 || st.Size() > MaxSize {
		return nil, ErrArtifact
	}
	b, err := readOpened(file, st.Size())
	if err != nil {
		return nil, err
	}
	d := Descriptor{Format: "starter-edge-artifact/v1", Filename: binaryName, Info: want, GoVersion: runtime.Version(), Size: st.Size(), SHA256: expectedSHA}
	if err = validateBytes(b, d); err != nil {
		return nil, err
	}
	return newBundle(d, b), nil
}

func readDescriptor(root *os.Root) (Descriptor, error) {
	var d Descriptor
	f, err := openNoFollow(root, manifestName)
	if err != nil {
		return d, ErrArtifact
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() < 1 || st.Size() > 4096 {
		return d, ErrArtifact
	}
	b, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(b) > 4096 || int64(len(b)) != st.Size() || httpinput.Decode(b, &d) != nil {
		return Descriptor{}, ErrArtifact
	}
	return d, nil
}

func Load(directory string, want agentmeta.Info) (*Bundle, error) {
	if !want.Valid() {
		return nil, ErrArtifact
	}
	root, err := openBundleRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	d, err := readDescriptor(root)
	if err != nil || d.Format != "starter-edge-artifact/v1" || d.Filename != binaryName || d.Info != want || d.Size < 1 || d.Size > MaxSize || !agentmeta.Digest(d.SHA256, 32) || d.GoVersion != runtime.Version() {
		return nil, ErrArtifact
	}
	b, err := readFixed(root, binaryName, d.Size)
	if err != nil {
		return nil, err
	}
	if err = validateBytes(b, d); err != nil {
		return nil, err
	}
	return newBundle(d, b), nil
}

func validateBytes(b []byte, d Descriptor) error {
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != d.SHA256 {
		return ErrArtifact
	}
	exe, err := elf.NewFile(bytes.NewReader(b))
	if err != nil {
		return ErrArtifact
	}
	defer exe.Close()
	machine := elf.EM_X86_64
	if d.Info.GOARCH == "arm64" {
		machine = elf.EM_AARCH64
	}
	if !d.Info.Valid() || exe.Machine != machine || exe.Class != elf.ELFCLASS64 || exe.Type != elf.ET_EXEC || exe.Data != elf.ELFDATA2LSB {
		return ErrArtifact
	}
	info, err := buildinfo.Read(bytes.NewReader(b))
	if err != nil || info.Path != commandPackage || info.Main.Path != "github.com/XUJiahua/starter/server" || info.GoVersion != d.GoVersion {
		return ErrArtifact
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		if _, exists := settings[s.Key]; exists {
			return ErrArtifact
		}
		settings[s.Key] = s.Value
	}
	if settings["GOOS"] != "linux" || settings["GOARCH"] != d.Info.GOARCH || settings["CGO_ENABLED"] != "0" || settings["-buildmode"] != "exe" {
		return ErrArtifact
	}
	if settings["-trimpath"] != "true" || !agentmeta.SnapshotIdentity(b, d.Info) {
		return ErrArtifact
	}
	return nil
}
