package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/XUJiahua/starter/server/internal/starter/advanced"
)

type manifestPaths []string

func (p *manifestPaths) String() string { return "reviewed public declaration files" }
func (p *manifestPaths) Set(value string) error {
	if len(*p) >= 16 || value == "" {
		return errors.New("at most16 explicit declaration files")
	}
	*p = append(*p, value)
	return nil
}

// This read-only offline command validates the entire finite compiled set before
// any DB/secret/network access. It never installs source or executes hooks.
func checkAdvanced(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("advanced-check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var paths manifestPaths
	flags.Var(&paths, "manifest", "public advanced declaration; repeat to validate a whole set")
	if flags.Parse(args) != nil || flags.NArg() != 0 || len(paths) == 0 {
		return errors.New("usage: starterctl advanced-check -manifest /absolute/tunnel.json")
	}
	manifests := make([]advanced.Manifest, 0, len(paths))
	digests := make([]string, 0, len(paths))
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return errors.New("advanced declaration unavailable")
		}
		raw, err := io.ReadAll(io.LimitReader(file, 32769))
		file.Close()
		if err != nil || len(raw) > 32768 {
			return errors.New("invalid advanced declaration size")
		}
		manifest, err := advanced.Decode(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		digests = append(digests, hex.EncodeToString(sum[:]))
		manifests = append(manifests, manifest)
	}
	if err := advanced.ValidateSet(manifests, "1.0.0"); err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(struct {
		Status    string              `json:"status"`
		Manifests []advanced.Manifest `json:"manifests"`
		SHA256    []string            `json:"sha256"`
	}{"valid", manifests, digests})
}
