package oidcauth

import (
	"context"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"testing"
)

func TestTrustedReferenceKeepsRefresh(t *testing.T) {
	f := setup(t, true)
	ctx := context.Background()
	service := f.auth
	login := f.login(0)
	before := f.row(login.Token)
	if before.AuthProfile != "standard" {
		t.Fatal("fixed profile not persisted")
	}
	f.expire(login.Token)
	_, after, e := service.AuthenticateReference(ctx, passwordauth.Hash(login.Token))
	must(t, e)
	if !after.ExpiresAt.After(identitystore.Now()) || !after.AbsoluteExpiresAt.Equal(before.AbsoluteExpiresAt) || after.RefreshCipher == nil || *after.RefreshCipher == *before.RefreshCipher {
		t.Fatal("canonical refresh/absolute lifetime lost")
	}
	if _, _, e = service.Authenticate(ctx, passwordauth.Hash(login.Token)); !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("hash accepted as raw HTTP credential")
	}
	must(t, service.Logout(ctx, login.Token))
	if _, _, e = service.AuthenticateReference(ctx, passwordauth.Hash(login.Token)); !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("logout bypass")
	}
}

// The internal gateway reference must inherit the provider's actual mode. A
// refresh-only remote change is observed at renewal, never advertised as a
// universal ten-second remote-revocation guarantee.
func TestTrustedReferenceDistinguishesRemoteRevocationMode(t *testing.T) {
	f := setup(t, true, false)
	ctx := context.Background()
	for i, noIntrospection := range []bool{true, false} {
		login := f.login(i)
		before := f.op[i].IntrospectionCalls.Load()
		_, _, e := f.auth.AuthenticateReference(ctx, passwordauth.Hash(login.Token))
		must(t, e)
		f.op[i].Users.Disable("same-sub", true)
		_, _, e = f.auth.AuthenticateReference(ctx, passwordauth.Hash(login.Token))
		if noIntrospection {
			must(t, e)
			if f.op[i].IntrospectionCalls.Load() != before {
				t.Fatal("refresh-only reference fabricated introspection")
			}
			f.expire(login.Token)
			if _, _, e = f.auth.AuthenticateReference(ctx, passwordauth.Hash(login.Token)); e == nil {
				t.Fatal("failed remote renewal accepted")
			}
			var count int64
			must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login.Token)).Count(&count).Error)
			if count != 0 {
				t.Fatal("unknown/failed rotating refresh retained reusable session")
			}
		} else {
			if e == nil {
				t.Fatal("reference skipped live introspection")
			}
			if f.op[i].IntrospectionCalls.Load() != before+2 {
				t.Fatal("reference introspection was cached")
			}
		}
	}
}

// A gateway reference on an introspection provider fails closed while the
// provider is unreachable, keeps the session for recovery, and rejects it once
// the account is disabled locally. Together with the core tunnel revocation
// cases (local sessions), this covers the OIDC-only part of the tunnel lease
// check without a Keycloak instance per mode.
func TestTrustedReferenceProviderOutageAndLocalAccountRevocation(t *testing.T) {
	f := setup(t, false)
	ctx := context.Background()
	login := f.login(0)
	hash := passwordauth.Hash(login.Token)
	_, _, e := f.auth.AuthenticateReference(ctx, hash)
	must(t, e)
	f.op[0].Unavailable.Store(true)
	if _, _, e = f.auth.AuthenticateReference(ctx, hash); !errors.Is(e, oidcclient.ErrUnavailable) {
		t.Fatalf("provider outage accepted or misclassified: %v", e)
	}
	f.op[0].Unavailable.Store(false)
	_, _, e = f.auth.AuthenticateReference(ctx, hash)
	must(t, e)
	row := f.row(login.Token)
	var account identitystore.Account
	must(t, f.db.Where("id=?", row.AccountID).Take(&account).Error)
	_, e = f.admin.SetAccountEnabled(f.ctx, account.ID, identityadmin.AccountStateInput{Version: account.Version, Enabled: false, Reason: "local revocation"})
	must(t, e)
	if _, _, e = f.auth.AuthenticateReference(ctx, hash); !errors.Is(e, ErrUnauthenticated) {
		t.Fatalf("locally disabled account accepted: %v", e)
	}
}
