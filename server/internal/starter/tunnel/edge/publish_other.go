//go:build !linux && !darwin

package edge

func renameNew(int, string, string) error { return ErrAgentConfig }
