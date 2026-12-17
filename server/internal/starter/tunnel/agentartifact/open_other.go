//go:build !linux && !darwin

package agentartifact

import "os"

// Other control platforms retain the disabled-module core; approved native
// agent distribution has not been verified on them.
func openNoFollow(root *os.Root, name string) (*os.File, error) { return nil, ErrArtifact }
