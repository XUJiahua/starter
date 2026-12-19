package tunnel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func assertGatewayLogoutPendingCanonicalOrdering(t *testing.T, f *serviceFixture) {
	t.Helper()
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
	anchor := time.Now().UTC().Truncate(time.Microsecond)
	expires := anchor.Add(2 * time.Minute)
	state := func(ch string) string { return strings.Repeat(ch, 43) }
	record := func(ch string, issued time.Time) error {
		return f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state(ch), issued, expires)
	}
	if e := record("A", anchor); e != nil {
		t.Fatal(e)
	}
	var row gatewayLogoutPending
	if e := f.db.Where("state_hash=?", logoutStateHash(state("A"))).Take(&row).Error; e != nil {
		t.Fatal(e)
	}
	if !canonicalGatewayLogoutTime(row.IssuedAt).Equal(anchor) || row.IssuedAt.Nanosecond()%1000 != 0 {
		t.Fatalf("stored issuedAt not canonical microsecond: %v", row.IssuedAt)
	}
	// Equal and positive/negative sub-microsecond offsets must canonicalize to
	// the same stored microsecond and fail closed, never count as newer.
	for _, tc := range []struct {
		name   string
		issued time.Time
	}{
		{"equal", anchor},
		{"negative-nanosecond", anchor.Add(-time.Nanosecond)},
		{"positive-submicrosecond", anchor.Add(999 * time.Nanosecond)},
		{"older-microsecond", anchor.Add(-time.Microsecond)},
	} {
		if e := record("B", tc.issued); !errors.Is(e, ErrGatewayLogoutPendingSuperseded) {
			t.Fatalf("%s issuedAt did not fail closed: %v", tc.name, e)
		}
		if _, e := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state("A"), ""); e != nil {
			t.Fatalf("%s overwrote canonical pending: %v", tc.name, e)
		}
	}
	// Strictly newer microsecond boundary supersedes; old/equal remain rejected.
	if e := record("C", anchor.Add(time.Microsecond)); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state("A"), ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("old canonical pending survived newer microsecond: %v", e)
	}
	if _, e := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state("C"), ""); e != nil {
		t.Fatalf("newer canonical pending rejected: %v", e)
	}
	for _, tc := range []struct {
		name   string
		issued time.Time
	}{
		{"older", anchor.Add(500 * time.Nanosecond)},
		{"equal-newer", anchor.Add(time.Microsecond)},
		{"submicrosecond-above-newer", anchor.Add(time.Microsecond + 999*time.Nanosecond)},
	} {
		if e := record("D", tc.issued); !errors.Is(e, ErrGatewayLogoutPendingSuperseded) {
			t.Fatalf("%s after canonical newer did not fail closed: %v", tc.name, e)
		}
	}
	// Two microsecond step crosses the next canonical boundary and supersedes.
	if e := record("E", anchor.Add(2*time.Microsecond)); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state("E"), ""); e != nil {
		t.Fatal(e)
	}
	// Canonicalization must not widen the 5-minute expiry contract.
	if e := f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state("F"), anchor, anchor.Add(5*time.Minute+2*time.Second)); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("canonicalization widened 5-minute expiry: %v", e)
	}
}
