package edge

import "golang.org/x/sys/unix"

// Keep publication a single operation even when the process dies during it.
func renameNew(dir int, from, to string) error {
	return unix.Renameat2(dir, from, dir, to, unix.RENAME_NOREPLACE)
}
