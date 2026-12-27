//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"io"
	"os"
	"strings"
	"syscall"
)

// The detailed form preserves the original single open and validation order.
// Reasons are fixed predicates, never an underlying error or caller path.
func readRegularDetailed(path string, limit, owner int, private bool) ([]byte, string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, "open_failed", ErrService
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, "stat_failed", ErrService
	}
	if !st.Mode().IsRegular() {
		return nil, "type_rejected", ErrService
	}
	if st.Size() < 1 || st.Size() > int64(limit) {
		return nil, "size_rejected", ErrService
	}
	if st.Mode().Perm()&0022 != 0 {
		return nil, "writable_mode_rejected", ErrService
	}
	if owner >= 0 && int(st.Sys().(*syscall.Stat_t).Uid) != owner {
		return nil, "owner_mismatch", ErrService
	}
	if private && st.Mode().Perm()&0077 != 0 {
		return nil, "private_mode_rejected", ErrService
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, "read_failed", ErrService
	}
	if len(b) > limit {
		return nil, "read_limit_exceeded", ErrService
	}
	return b, "", nil
}

func directoryDetailed(path string, mode os.FileMode, uid, gid int, create bool) (string, error) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := ""
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "path_component_rejected", ErrService
		}
		current += "/" + part
		leaf := i == len(parts)-1
		st, err := os.Lstat(current)
		if os.IsNotExist(err) && create {
			if os.Mkdir(current, 0700) != nil {
				return "mkdir_failed", ErrService
			}
			owner, group, permissions := 0, 0, os.FileMode(0755)
			if leaf {
				owner, group, permissions = uid, gid, mode
			}
			if os.Chown(current, owner, group) != nil {
				return "chown_failed", ErrService
			}
			if os.Chmod(current, permissions) != nil {
				return "chmod_failed", ErrService
			}
			st, err = os.Lstat(current)
			if err != nil {
				return "created_stat_failed", ErrService
			}
		}
		if err != nil {
			return "lookup_failed", ErrService
		}
		wantUID := 0
		if leaf {
			wantUID = uid
		}
		if reason := directoryMetadataReason(st, leaf, mode, wantUID); reason != "" {
			return reason, ErrService
		}
	}
	return "", nil
}

func directoryMetadataReason(st os.FileInfo, leaf bool, mode os.FileMode, wantUID int) string {
	if !st.IsDir() {
		return "type_rejected"
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return "symlink_rejected"
	}
	if st.Mode().Perm()&0022 != 0 {
		return "writable_mode_rejected"
	}
	if int(st.Sys().(*syscall.Stat_t).Uid) != wantUID {
		return "owner_mismatch"
	}
	if leaf && st.Mode().Perm() != mode {
		return "mode_mismatch"
	}
	return ""
}
