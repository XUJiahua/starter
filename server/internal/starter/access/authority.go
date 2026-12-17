package access

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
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
	if len(rows) == 0 {
		return "", ErrUnavailable
	}
	type identityVersion struct {
		AccountID                                 string
		AccountVersion, PlatformAssignmentVersion int64
		TenantID                                  string
		TenantVersion                             int64
		MemberID                                  string
		MemberVersion, AssignmentVersion          int64
	}
	projectIdentity := func(r identitystore.PermissionRow) identityVersion {
		return identityVersion{r.AccountID, r.AccountVersion, r.PlatformAssignmentVersion, r.TenantID, r.TenantVersion, r.MemberID, r.MemberVersion, r.AssignmentVersion}
	}
	base := projectIdentity(rows[0])
	if base.AccountID == "" || base.AccountVersion < 1 || base.PlatformAssignmentVersion < 1 || base.TenantID != "" && (base.TenantVersion < 1 || base.MemberID == "" || base.MemberVersion < 1 || base.AssignmentVersion < 1) {
		return "", ErrUnavailable
	}
	type permissionVersion struct {
		RoleID      string
		RoleVersion int64
		Key, Range  string
	}
	projected := make([]permissionVersion, 0, len(rows))
	roles := make(map[string]int64)
	for _, row := range rows {
		if projectIdentity(row) != base {
			return "", ErrUnavailable
		}
		if row.RoleID != "" {
			if row.RoleVersion < 1 {
				return "", ErrUnavailable
			}
			if old, ok := roles[row.RoleID]; ok && old != row.RoleVersion {
				return "", ErrUnavailable
			}
			roles[row.RoleID] = row.RoleVersion
		}
		if len(roles) > 128 {
			return "", ErrAuthorityVersionLimit
		}
		projected = append(projected, permissionVersion{row.RoleID, row.RoleVersion, row.PermissionKey, row.DataRange})
	}
	sort.Slice(projected, func(i, j int) bool {
		a, b := projected[i], projected[j]
		if a.RoleID != b.RoleID {
			return a.RoleID < b.RoleID
		}
		if a.RoleVersion != b.RoleVersion {
			return a.RoleVersion < b.RoleVersion
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		return a.Range < b.Range
	})
	unique := projected[:0]
	for _, row := range projected {
		if len(unique) == 0 || unique[len(unique)-1] != row {
			unique = append(unique, row)
		}
	}
	keys = append([]string(nil), keys...)
	sort.Strings(keys)
	h := sha256.New()
	_, _ = io.WriteString(h, "starter-authority-version/1\x00")
	// Encode the shared account/member projection once, retaining every actual
	// role version and permission row. Avoid O(rows) copies of identity fields
	// and the extra whole-JSON/string/hash buffers on ordinary authorization.
	if err := json.NewEncoder(h).Encode(struct {
		Identity identityVersion
		Keys     []string
		Rows     []permissionVersion
	}{base, keys, unique}); err != nil {
		return "", ErrUnavailable
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
