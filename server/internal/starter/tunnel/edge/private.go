package edge

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

// A running Agent holds a shared directory lock for its lifetime. Registration
// takes the exclusive lock only after input, never while waiting at the terminal.
// Root confines every temporary file and rename to the same checked directory.
type privateStore struct {
	root *os.Root
	dir  *os.File
	name string
	cfg  Config
}

func (s *privateStore) close() {
	s.dir.Close()
	s.root.Close()
}

func openStore(cfg Config, write bool) (*privateStore, error) {
	if !agentmeta.CanonicalUUID(cfg.AgentID) {
		return nil, ErrAgentConfig
	}
	parent := filepath.Dir(cfg.CredentialFile)
	check, err := os.Lstat(parent)
	if err != nil || !check.IsDir() || check.Mode().Perm() != 0700 || filepath.Clean(cfg.CredentialFile) != cfg.CredentialFile {
		return nil, ErrAgentConfig
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return nil, ErrAgentConfig
	}
	dir, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, ErrAgentConfig
	}
	store := &privateStore{root, dir, filepath.Base(cfg.CredentialFile), cfg}
	opened, err := dir.Stat()
	how := syscall.LOCK_SH
	if write {
		how = syscall.LOCK_EX
	}
	if err != nil || !os.SameFile(check, opened) || opened.Mode().Perm() != 0700 ||
		(os.Geteuid() != 0 || write) && opened.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) ||
		syscall.Flock(int(dir.Fd()), how|syscall.LOCK_NB) != nil {
		store.close()
		return nil, ErrAgentConfig
	}
	return store, nil
}

func (s *privateStore) read() (Credential, os.FileInfo, error) {
	st, err := s.root.Lstat(s.name)
	if os.IsNotExist(err) {
		return Credential{}, nil, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() > 4096 || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return Credential{}, nil, ErrAgentConfig
	}
	parent, err := s.dir.Stat()
	if err != nil || parent.Sys().(*syscall.Stat_t).Uid != st.Sys().(*syscall.Stat_t).Uid {
		return Credential{}, nil, ErrAgentConfig
	}
	f, err := s.root.OpenFile(s.name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Credential{}, nil, ErrAgentConfig
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) {
		return Credential{}, nil, ErrAgentConfig
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return Credential{}, nil, ErrAgentConfig
	}
	c, err := ParseCredential(raw, s.cfg.AgentID, s.cfg.ControlURL)
	return c, st, err
}

func (s *privateStore) required() (Credential, error) {
	c, st, err := s.read()
	if err != nil || st == nil {
		return Credential{}, ErrAgentConfig
	}
	return c, nil
}

// CheckRegistration performs a read-only preflight and releases the lock.
// Register checks everything again before making its sole HTTP attempt.
func CheckRegistration(cfg Config) error {
	if _, _, err := cfg.validate(); err != nil {
		return err
	}
	s, err := openStore(cfg, true)
	if err != nil {
		return err
	}
	defer s.close()
	_, _, err = s.read()
	return err
}

func (s *privateStore) reserve() (*os.File, string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, "", ErrAgentConfig
	}
	temp := ".credential-" + hex.EncodeToString(random[:])
	file, err := s.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, "", ErrAgentConfig
	}
	return file, temp, nil
}

func (s *privateStore) publish(temp string, written os.FileInfo, old Credential, before os.FileInfo) error {
	file, e := s.root.Lstat(temp)
	if e != nil || !os.SameFile(file, written) || !file.Mode().IsRegular() || file.Mode().Perm() != 0600 || file.Sys().(*syscall.Stat_t).Nlink != 1 || file.Size() != written.Size() {
		return ErrEnrollment
	}
	c, now, err := s.read()
	if err != nil || c != old || (now == nil) != (before == nil) {
		return ErrEnrollment
	}
	if before == nil {
		// Never clobber an unexpected destination on first registration.
		if renameNew(int(s.dir.Fd()), temp, s.name) != nil {
			return ErrEnrollment
		}
	} else if !os.SameFile(before, now) || s.root.Rename(temp, s.name) != nil {
		return ErrEnrollment
	}
	if s.dir.Sync() != nil {
		return ErrEnrollment
	}
	return nil
}
