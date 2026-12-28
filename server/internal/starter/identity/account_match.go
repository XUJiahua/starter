package identity

import "errors"

var ErrAccountChanged = errors.New("account condition failed")

// AccountMatch is a rejection-only condition. It cannot select credentials,
// authorize an operation, or provide a Principal. A nil slice is unconditional.
type AccountMatch []string

func (values AccountMatch) Check(kind string, principal Principal) error {
	if len(values) == 0 {
		return nil
	}
	// A restricted first-password session still uses local credentials.
	// The caller checks the route-specific session restriction independently.
	if kind == "password_change" {
		kind = "local"
	}
	if len(values) != 1 || kind != "local" && kind != "oidc" || values[0] != kind+":"+principal.Subject {
		return ErrAccountChanged
	}
	return nil
}
