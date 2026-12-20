package tunnel

import (
	"context"
	"errors"
	"strings"
	"sync"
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
	issued := time.Now().UTC()
	expires := issued.Add(2 * time.Minute)
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state1, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("missing pending accepted: %v", e)
	}
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state1, issued, expires); e != nil {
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
	issued2 := issued.Add(time.Second)
	expires2 := issued2.Add(2 * time.Minute)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state2, issued2, expires2); e != nil {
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
	issued3 := issued2.Add(time.Second)
	expires3 := issued3.Add(2 * time.Minute)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state3, issued3, expires3); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&gatewayLogoutPending{}).Where("state_hash=?", logoutStateHash(state3)).Updates(map[string]any{"created_at": time.Now().UTC().Add(-10 * time.Minute), "issued_at": time.Now().UTC().Add(-9 * time.Minute), "expires_at": time.Now().UTC().Add(-time.Minute)}).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state3, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("expired pending accepted: %v", e)
	}
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state3, reqToken); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("expired pending consumed: %v", e)
	}
	state4 := strings.Repeat("E", 43)
	issued4 := issued3.Add(time.Second)
	expires4 := issued4.Add(2 * time.Minute)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state4, issued4, expires4); e != nil {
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
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state4, issued4, time.Now().UTC().Add(10*time.Minute)); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatal("overlong expiry accepted")
	}
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, "bad", issued4, expires4); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatal("invalid state accepted")
	}
}

func TestParseUnifiedLogoutResponseStrictContract(t *testing.T) {
	now := time.Now().UTC()
	host := "edge.example"
	issued := now.Add(-time.Second).Format(time.RFC3339Nano)
	expires := now.Add(2 * time.Minute).Format(time.RFC3339Nano)
	good := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43) + `","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`)
	if _, _, _, ok := parseUnifiedLogoutResponse(good, host, now); !ok {
		t.Fatal("valid unified redirect rejected")
	}
	base := `https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43)
	for _, raw := range []string{
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fother.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + strings.Repeat("A", 43) + `","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`,
		`{"data":{"redirectUrl":"` + base + `&extra=1","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`,
		`{"data":{"redirectUrl":"` + base + `&state=` + strings.Repeat("A", 43) + `","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`,
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=short","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`,
		`{"data":{"redirectUrl":"` + base + `","issuedAt":"` + issued + `","expiresAt":"` + now.Add(10*time.Minute).Format(time.RFC3339Nano) + `"}}`,
		`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=%zz","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`,
		`{"data":{"redirectUrl":"` + base + `","issuedAt":"` + now.Add(time.Minute).Format(time.RFC3339Nano) + `","expiresAt":"` + expires + `"}}`,
		`{"data":{"redirectUrl":"` + base + `","issuedAt":"` + issued + `","expiresAt":"` + issued + `"}}`,
	} {
		if _, _, _, ok := parseUnifiedLogoutResponse([]byte(raw), host, now); ok {
			t.Fatalf("invalid unified redirect accepted: %s", raw)
		}
	}
}

func TestGatewayLogoutPendingIssuedAtSupersedesOnlyNewer(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	gatewaySecret, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch), "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	base := time.Now().UTC()
	stateOld, stateNew, stateNewer := strings.Repeat("A", 43), strings.Repeat("B", 43), strings.Repeat("C", 43)
	issuedOld := base
	expiresOld := base.Add(2 * time.Minute)
	issuedNew := base.Add(time.Second)
	expiresNew := issuedNew.Add(2 * time.Minute)
	issuedNewer := base.Add(2 * time.Second)
	expiresNewer := issuedNewer.Add(2 * time.Minute)
	// Newer Begin response arrives first, older response arrives second.
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, stateNew, issuedNew, expiresNew); e != nil {
		t.Fatal(e)
	}
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, stateOld, issuedOld, expiresOld); !errors.Is(e, ErrGatewayLogoutPendingSuperseded) {
		t.Fatalf("older reverse response did not fail closed: %v", e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", stateNew, ""); e != nil {
		t.Fatalf("newer pending was overwritten by older response: %v", e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", stateOld, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("older pending unexpectedly valid: %v", e)
	}
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, strings.Repeat("D", 43), issuedNew, expiresNew); !errors.Is(e, ErrGatewayLogoutPendingSuperseded) {
		t.Fatalf("equal-issued response did not fail closed: %v", e)
	}
	// A strictly newer response supersedes the current pending.
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, stateNewer, issuedNewer, expiresNewer); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", stateNew, ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("superseded newer pending accepted: %v", e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", stateNewer, ""); e != nil {
		t.Fatalf("even-newer pending rejected: %v", e)
	}
}

func TestGatewayLogoutPendingPreservesIndexConflictError(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch1, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	gateway1, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch1), "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	launch2, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	gateway2, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch2), "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	base := time.Now().UTC()
	stateConflict := strings.Repeat("A", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gateway1, "edge.example", app, stateConflict, base, base.Add(2*time.Minute)); e != nil {
		t.Fatal(e)
	}
	// A different gateway session reuses the same state hash: primary-key conflict
	// must return the wrapped database error without deleting the existing row,
	// retrying, or reclassifying as a normal invalid callback.
	err := f.s.RecordGatewayLogoutPending(context.Background(), gateway2, "edge.example", app, stateConflict, base, base.Add(2*time.Minute))
	if err == nil || errors.Is(err, ErrGatewayAuthentication) || errors.Is(err, ErrGatewayLogoutPendingSuperseded) || !strings.Contains(err.Error(), "record gateway logout pending") {
		t.Fatalf("index conflict was hidden or retried: %v", err)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gateway1, "edge.example", stateConflict, ""); e != nil {
		t.Fatalf("conflict mutation did not roll back existing pending: %v", e)
	}
}

func TestGatewayLogoutPendingTimeInsideLockAndFreshConsumeRecheck(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	gatewaySecret, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch), "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	base := time.Now().UTC()
	var clockMu sync.Mutex
	current := base
	gatewayLogoutClock = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return current
	}
	defer func() {
		gatewayLogoutClock = func() time.Time { return time.Now().UTC() }
		gatewayLogoutBeforeLockTestHook = nil
	}()
	advance := func(d time.Duration) {
		clockMu.Lock()
		current = current.Add(d)
		clockMu.Unlock()
	}
	reset := func(v time.Time) {
		clockMu.Lock()
		current = v
		clockMu.Unlock()
	}
	runAcrossLockWait := func(op func() error) error {
		entered := make(chan struct{})
		release := make(chan struct{})
		gatewayLogoutBeforeLockTestHook = func(context.Context) {
			close(entered)
			<-release
		}
		result := make(chan error, 1)
		go func() { result <- op() }()
		<-entered
		advance(3 * time.Minute)
		close(release)
		gatewayLogoutBeforeLockTestHook = nil
		return <-result
	}
	state1 := strings.Repeat("A", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state1, base, base.Add(2*time.Minute)); e != nil {
		t.Fatal(e)
	}
	if e = runAcrossLockWait(func() error {
		_, err := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state1, "")
		return err
	}); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("verify did not reject pending expired while waiting for lock: %v", e)
	}
	reset(base)
	state2 := strings.Repeat("B", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state2, base.Add(time.Second), base.Add(3*time.Minute)); e != nil {
		t.Fatal(e)
	}
	if e = runAcrossLockWait(func() error {
		return f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state2, strings.Repeat("a", 64))
	}); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("consume did not reject pending expired while waiting for lock: %v", e)
	}
	var consumed int64
	if e = f.db.Model(&gatewayLogoutPending{}).Where("consumed_at IS NOT NULL").Count(&consumed).Error; e != nil || consumed != 0 {
		t.Fatalf("expired lock wait consumed pending: %d %v", consumed, e)
	}
	// Record also evaluates time after waiting for the namespace lock.
	reset(base)
	state3 := strings.Repeat("C", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state3, base.Add(2*time.Second), base.Add(3*time.Minute)); e != nil {
		t.Fatal(e)
	}
	reset(base)
	state4 := strings.Repeat("D", 43)
	if e = runAcrossLockWait(func() error {
		return f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state4, base.Add(3*time.Second), base.Add(3*time.Minute))
	}); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("record did not reject response expired while waiting for lock: %v", e)
	}
	// Consume re-reads fresh time immediately before UPDATE, so advancing time
	// between its initial validation and conditional update rejects.
	reset(base)
	state5 := strings.Repeat("E", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state5, base.Add(4*time.Second), base.Add(5*time.Minute)); e != nil {
		t.Fatal(e)
	}
	calls := 0
	gatewayLogoutClock = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		calls++
		if calls >= 2 {
			return current.Add(10 * time.Minute)
		}
		return current
	}
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state5, strings.Repeat("b", 64)); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("consume accepted stale pre-update time: %v", e)
	}
	var state5Row gatewayLogoutPending
	if err := f.db.Where("state_hash=?", logoutStateHash(state5)).Take(&state5Row).Error; err != nil || state5Row.ConsumedAt != nil {
		t.Fatalf("stale-time consume mutated pending: %+v %v", state5Row, err)
	}
}

func TestGatewayLogoutPendingIssuedAtCanonicalMicrosecondsSQLite(t *testing.T) {
	f := setupService(t)
	assertGatewayLogoutPendingCanonicalOrdering(t, f)
}
