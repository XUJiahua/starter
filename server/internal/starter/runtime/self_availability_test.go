package runtime

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

// A failed profile lookup must not invalidate an otherwise live login in the SPA.
func TestSelfLookupUnavailablePreservesSession(t *testing.T) {
	f := attachmentSetup(t)
	var unavailable string
	mustAdmin(t, f.db.Callback().Query().Before("gorm:query").Register("profile_failure", func(tx *gorm.DB) {
		if unavailable != "" && tx.Statement.Schema != nil && tx.Statement.Schema.Table == unavailable {
			tx.AddError(errors.New("private storage detail"))
		}
	}))
	for _, path := range []string{"/starter/me", "/starter/account"} {
		t.Run(path, func(t *testing.T) {
			for _, table := range []string{"starter_password_credentials", "starter_accounts"} {
				t.Run(table, func(t *testing.T) {
					unavailable = table
					defer func() { unavailable = "" }()
					w := f.call(t, 0, "GET", path, "", 503)
					if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" ||
						strings.Contains(w.Body.String(), "private storage detail") || strings.Contains(w.Body.String(), "account") {
						t.Fatal("failure exposed profile information or changed credentials")
					}
					unavailable = ""
					f.call(t, 0, "GET", path, "", 200)
				})
			}
		})
	}
	mustAdmin(t, f.db.Exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.subjects[0], "gva:")).Error)
	for _, path := range []string{"/starter/me", "/starter/account"} {
		f.call(t, 0, "GET", path, "", 401)
	}
}
