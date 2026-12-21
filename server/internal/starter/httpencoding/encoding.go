// Package httpencoding handles the two fixed representations of trusted build bytes.
package httpencoding

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strings"
)

// Gzip is computed once from trusted build bytes, never from request data.
// Keep only representations that reduce storage and transport size.
func Gzip(data []byte) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(data); err != nil {
		return nil
	}
	if err := w.Close(); err != nil || b.Len() >= len(data) {
		return nil
	}
	return b.Bytes()
}

// SelectGzip selects between gzip and identity per RFC 9110 section 12.5.3.
// Absent/empty headers retain the original representation. Invalid or duplicate
// coding weights cannot override an explicit exclusion.
func SelectGzip(h http.Header, available bool) (encoded, acceptable bool) {
	weights := map[string]int{}
	for _, line := range h.Values("Accept-Encoding") {
		for _, item := range strings.Split(line, ",") {
			parts := strings.Split(item, ";")
			coding := strings.ToLower(strings.TrimSpace(parts[0]))
			if coding == "x-gzip" {
				coding = "gzip"
			}
			if coding != "gzip" && coding != "identity" && coding != "*" {
				continue
			}
			q := 1000
			if len(parts) > 1 {
				key, value, ok := strings.Cut(strings.TrimSpace(parts[1]), "=")
				if len(parts) != 2 || !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
					q = 0
				} else {
					q = encodingQuality(strings.TrimSpace(value))
				}
			}
			if old, exists := weights[coding]; !exists || q < old {
				weights[coding] = q
			}
		}
	}
	gzipWeight, explicitGzip := weights["gzip"]
	if !explicitGzip {
		gzipWeight = weights["*"]
	}
	identityWeight, explicitIdentity := weights["identity"]
	if !explicitIdentity {
		identityWeight = 1000
		if wildcard, exists := weights["*"]; exists && wildcard == 0 {
			identityWeight = 0
		}
	}
	if available && gzipWeight > 0 && (!explicitIdentity || gzipWeight >= identityWeight) {
		return true, true
	}
	return false, identityWeight > 0
}

// HTTP qvalue has at most three fractional decimal digits and lies in [0,1].
func encodingQuality(s string) int {
	if s == "0" {
		return 0
	}
	if s == "1" {
		return 1000
	}
	if len(s) < 2 || len(s) > 5 || (s[0] != '0' && s[0] != '1') || s[1] != '.' {
		return 0
	}
	q, place := 0, 100
	for _, digit := range s[2:] {
		if digit < '0' || digit > '9' || (s[0] == '1' && digit != '0') {
			return 0
		}
		q += int(digit-'0') * place
		place /= 10
	}
	if s[0] == '1' {
		return 1000
	}
	return q
}
