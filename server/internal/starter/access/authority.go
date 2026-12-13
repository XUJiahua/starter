package access

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
)

var ErrAuthorityVersionLimit = errors.New("authorization version exceeds capture budget")

// AuthorityVersion fences a single asynchronous operation against governance ABA.
// It is derived from the same SQL snapshot as this Decision, never a second
// membership query or effective-permission-only frontend fingerprint. A caller
// must reauthorize at commit; this is neither identity nor a reusable permission.
func (d Decision) AuthorityVersion() (string, error) {
	if d.subject == "" || len(d.keys) == 0 {
		return "", ErrForbidden
	}
	if d.authorityError != nil {
		return "", d.authorityError
	}
	if d.authorityVersion == "" {
		return "", ErrUnavailable
	}
	return d.authorityVersion, nil
}

func snapshotAuthority(rows []identitystore.PermissionRow, keys []string) (string, error) {
	// Ordinary authorization retains its existing union/intersection behavior.
	// Only explicit version-capture operations fail this independent bound.
	if len(rows) > 4096 || len(keys) > 64 {
		return "", ErrAuthorityVersionLimit
	}
	roles := make(map[string]bool)
	encoded := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.AccountID == "" || row.AccountVersion < 1 {
			return "", ErrUnavailable
		}
		if row.RoleID != "" {
			roles[row.RoleID] = true
		}
		if len(roles) > 128 {
			return "", ErrAuthorityVersionLimit
		}
		b, err := json.Marshal(row)
		if err != nil {
			return "", ErrUnavailable
		}
		encoded = append(encoded, string(b))
	}
	sort.Strings(encoded)
	unique := encoded[:0]
	for _, row := range encoded {
		if len(unique) == 0 || row != unique[len(unique)-1] {
			unique = append(unique, row)
		}
	}
	keys = append([]string(nil), keys...)
	sort.Strings(keys)
	b, err := json.Marshal(struct{ Keys, Rows []string }{keys, unique})
	if err != nil {
		return "", ErrUnavailable
	}
	h := sha256.Sum256(append([]byte("starter-authority-version/1\x00"), b...))
	return hex.EncodeToString(h[:]), nil
}
