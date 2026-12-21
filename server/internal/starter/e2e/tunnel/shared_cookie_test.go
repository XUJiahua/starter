package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSlowReaderExactSharedPageCookies(t *testing.T) {
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	ctx := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("p", 32)))
	source := "__Host-starter_gateway=" + token
	proof := "__Host-starter_page_" + ctx + "=" + token
	if !validSlowClientCookies(source, "", false) || !validSlowClientCookies(source+"; "+proof, ctx, true) {
		t.Fatal("exact fixture cookies rejected")
	}
	for _, raw := range []string{source, proof + "; " + source, source + "; " + proof + "; " + proof, source + "; other=" + token, source + "; " + strings.ReplaceAll(proof, ctx, token), source + "; " + proof + "; issues_session=" + token} {
		if validSlowClientCookies(raw, ctx, true) {
			t.Fatal("nonexact fixture cookies accepted")
		}
	}
	if validSlowClientCookies(source+"; "+proof, "", false) {
		t.Fatal("independent fixture accepted page proof")
	}
}
