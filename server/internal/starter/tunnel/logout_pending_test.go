package tunnel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestGatewayLogoutPendingLifecycleOneTimeAndBindings(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	token := launchToken(t, launch)
	gatewaySecret, e := f.s.ConsumeEntry(f.alice, token, "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	state1 := strings.Repeat("A", 43)
	expires := time.Now().UTC().Add(2 * time.Minute)
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state1, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("missing pending accepted: %v", e)
	}
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state1, expires); e != nil {
		t.Fatal(e)
	}
	got, e := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state1, "")
	if e != nil || got.ID != app.ID {
		t.Fatalf("valid pending rejected: %+v %v", got, e)
	}
	for _, tc := range []struct {
		name, token, host, state string
	}{
		{"wrong host", gatewaySecret, "other.example", state1},
		{"wrong state", gatewaySecret, "edge.example", strings.Repeat("B", 43)},
		{"wrong token", strings.Repeat("x", 43), "edge.example", state1},
		{"empty host", gatewaySecret, "", state1},
	} {
		if _, e := f.s.VerifyGatewayLogoutPending(context.Background(), tc.token, tc.host, tc.state, ""); !errors.Is(e, ErrGatewayAuthentication) {
			t.Fatalf("%s accepted: %v", tc.name, e)
		}
	}
	// A new initiation replaces the old pending state on the same gateway session/app/host.
	state2 := strings.Repeat("C", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state2, expires); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state1, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("superseded pending accepted: %v", e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, ""); e != nil {
		t.Fatal(e)
	}
	reqToken := strings.Repeat("a", 64)
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "other.example", state2, reqToken); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("cross-host consume accepted: %v", e)
	}
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, "short"); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("invalid request token accepted: %v", e)
	}
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, reqToken); e != nil {
		t.Fatal(e)
	}
	// Replay/new request rejected; only the lease of the request that consumed it
	// is accepted while its response/lease is still active.
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("replayed pending accepted: %v", e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, strings.Repeat("b", 64)); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("other request token accepted consumed pending: %v", e)
	}
	if got, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, reqToken); e != nil || got.ID != app.ID {
		t.Fatalf("same lease renewal rejected consumed pending: %+v %v", got, e)
	}
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, strings.Repeat("c", 64)); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("second consume accepted: %v", e)
	}

	// Expired pending is rejected by verify/consume even without waiting; bounded
	// cleanup removes it on the next record transaction.
	state3 := strings.Repeat("D", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state3, expires); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&gatewayLogoutPending{}).Where("state_hash=?", logoutStateHash(state3)).Updates(map[string]any{"created_at": time.Now().UTC().Add(-10 * time.Minute), "expires_at": time.Now().UTC().Add(-time.Minute)}).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state3, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("expired pending accepted: %v", e)
	}
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state3, reqToken); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("expired pending consumed: %v", e)
	}
	state4 := strings.Repeat("E", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state4, expires); e != nil {
		t.Fatal(e)
	}
	var expiredCount int64
	if e = f.db.Model(&gatewayLogoutPending{}).Where("state_hash=?", logoutStateHash(state3)).Count(&expiredCount).Error; e != nil || expiredCount != 0 {
		t.Fatalf("expired pending was not bounded-cleaned: %d %v", expiredCount, e)
	}

	// Disabled app/site or changed routing revision binds reject the old context.
	if e = f.db.Model(&Application{}).Where("id=?", app.ID).Update("enabled", false).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state4, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("disabled app pending accepted: %v", e)
	}
	if e = f.db.Model(&Application{}).Where("id=?", app.ID).Update("enabled", true).Error; e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&Site{}).Where("id=?", site.ID).Update("enabled", false).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state4, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("disabled site pending accepted: %v", e)
	}
	if e = f.db.Model(&Site{}).Where("id=?", site.ID).Update("enabled", true).Error; e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&Application{}).Where("id=?", app.ID).Update("routing_revision", app.RoutingRevision+1).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state4, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("stale routing revision pending accepted: %v", e)
	}
	// Future/out-of-contract expiry and state format fail closed on record.
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state4, time.Now().UTC().Add(10*time.Minute)); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatal("overlong expiry accepted")
	}
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, "bad", expires); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatal("invalid state accepted")
	}
}

func TestParseUnifiedLogoutResponseStrictContract(t *testing.T) {
	now := time.Now().UTC()
	host := "edge.example"
	good := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43) + `","expiresAt":"` + now.Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	if _, _, ok := parseUnifiedLogoutResponse(good, host, now); !ok {
		t.Fatal("valid unified redirect rejected")
	}
	for _, raw := range []string{
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fother.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43) + `","expiresAt":"` + now.Add(time.Minute).Format(time.RFC3339Nano) + `"}}`,
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43) + `&extra=1","expiresAt":"` + now.Add(time.Minute).Format(time.RFC3339Nano) + `"}}`,
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=short","expiresAt":"` + now.Add(time.Minute).Format(time.RFC3339Nano) + `"}}`,
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43) + `","expiresAt":"` + now.Add(10*time.Minute).Format(time.RFC3339Nano) + `"}}`,
	} {
		if _, _, ok := parseUnifiedLogoutResponse([]byte(raw), host, now); ok {
			t.Fatalf("invalid unified redirect accepted: %s", raw)
		}
	}
}
