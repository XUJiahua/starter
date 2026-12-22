package identityadmin

import (
	"crypto/rand"
	"encoding/hex"
	"math/big"
	"strings"
	"unicode"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/unicode/norm"
)

var pinyinArgs = pinyin.NewArgs()

// TenantSlug turns a display name into the readable base of a tenant ID: Han characters
// become toneless pinyin (one hyphen-separated syllable each; polyphones use the library's
// most common reading), Latin letters are folded to lowercase ASCII and every other run
// becomes one hyphen. The result satisfies access.ValidTenant and leaves room for a suffix.
// It is presentation only: it never proves identity or membership.
func TenantSlug(name string) string {
	var b strings.Builder
	hyphen := func() {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	for _, r := range norm.NFKD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(unicode.ToLower(r))
		case unicode.Is(unicode.Han, r):
			if p := pinyin.SinglePinyin(r, pinyinArgs); len(p) > 0 && p[0] != "" {
				hyphen()
				b.WriteString(p[0])
				hyphen()
			} else {
				hyphen()
			}
		default:
			hyphen()
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 90 {
		slug = strings.TrimRight(slug[:90], "-")
	}
	if slug == "" {
		return "tenant"
	}
	return slug
}

func randomSuffix() (string, error) {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", access.ErrUnavailable
	}
	return hex.EncodeToString(b), nil
}

// Character classes exclude look-alikes (0/O, 1/l/I) and shell/quoting characters so the
// value survives copy into chat, terminals and password managers.
var passwordClasses = []string{"ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "!#%+-=?@^_"}

const temporaryPasswordLength = 24

// TemporaryPassword returns a crypto/rand password with every class present. It is
// returned once to the administrator and never stored, logged or audited in clear.
func TemporaryPassword() (string, error) {
	all := strings.Join(passwordClasses, "")
	out := make([]byte, 0, temporaryPasswordLength)
	pick := func(set string) error {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return access.ErrUnavailable
		}
		out = append(out, set[n.Int64()])
		return nil
	}
	for _, set := range passwordClasses {
		if err := pick(set); err != nil {
			return "", err
		}
	}
	for len(out) < temporaryPasswordLength {
		if err := pick(all); err != nil {
			return "", err
		}
	}
	for i := len(out) - 1; i > 0; i-- { // Fisher–Yates, so class positions are not fixed
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", access.ErrUnavailable
		}
		out[i], out[j.Int64()] = out[j.Int64()], out[i]
	}
	return string(out), nil
}
