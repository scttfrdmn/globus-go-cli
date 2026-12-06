// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// TestAuthScopeIncludesViewIdentitySet pins the Auth login scopes to Python
// globus-cli's: openid, profile, email and view_identity_set, which makes
// userinfo return identity_set for `whoami --linked-identities` (#69).
func TestAuthScopeIncludesViewIdentitySet(t *testing.T) {
	got, ok := Scope(ServiceAuth)
	want := "openid profile email urn:globus:auth:scope:auth.globus.org:view_identity_set"
	if !ok || got != want {
		t.Fatalf("auth scope = %q, %v; want %q", got, ok, want)
	}
}

// TestHasLoginRequiresEveryLoginScope checks that a token stored before
// view_identity_set joined the Auth login scopes no longer counts as a login,
// so `globus login` runs again instead of reporting "already logged in".
func TestHasLoginRequiresEveryLoginScope(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	store, err := Store("p")
	if err != nil {
		t.Fatal(err)
	}
	put := func(svc Service, scope string) {
		t.Helper()
		rs, _ := ResourceServer(svc)
		if err := store.Store(&tokenstorage.TokenData{ResourceServer: rs, AccessToken: "at", Scope: scope}); err != nil {
			t.Fatal(err)
		}
	}

	if HasLogin("p", ServiceAuth) {
		t.Error("no stored token must not count as a login")
	}

	put(ServiceAuth, "openid profile email")
	put(ServiceTransfer, "urn:globus:auth:scope:transfer.api.globus.org:all")
	if HasLogin("p", ServiceAuth, ServiceTransfer) {
		t.Error("an Auth token without view_identity_set must not count as a login")
	}
	if !HasLogin("p", ServiceTransfer) {
		t.Error("the Transfer token has its login scope")
	}

	// Auth may return the granted scopes in any order.
	put(ServiceAuth, "urn:globus:auth:scope:auth.globus.org:view_identity_set email profile openid")
	if !HasLogin("p", ServiceAuth, ServiceTransfer) {
		t.Error("tokens with every login scope should count as a login")
	}
}
