// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// missingLoginText is MissingLoginError's message for message and command.
func missingLoginText(message, command string) string {
	return message + "\nPlease run:\n\n  " + command + "\n"
}

func TestMissingLoginMatchesPython(t *testing.T) {
	for _, tc := range []struct {
		servers []string
		message string
		command string
	}{
		{[]string{"auth.globus.org"}, "Missing login for Globus Auth.", "globus login"},
		{[]string{"transfer.api.globus.org"}, "Missing login for Globus Transfer.", "globus login"},
		{[]string{"groups.api.globus.org"}, "Missing login for Globus Groups.", "globus login"},
		{[]string{"search.api.globus.org"}, "Missing login for Globus Search.", "globus login"},
		{[]string{"flows.globus.org"}, "Missing login for Globus Flows.", "globus login"},
		{[]string{"funcx_service"}, "Missing login for Globus Compute.", "globus login"},
		// A plain login does not request Timers.
		{[]string{"524230d7-ea86-4a52-8312-86065a9e0417"}, "Missing login for Globus Timers.", "globus login --scopes timers"},
		// Any other resource server is named by its ID.
		{[]string{"12b3a34c-b818-4e5c-87e9-a294f43a845c"}, "Missing login for 12b3a34c-b818-4e5c-87e9-a294f43a845c.", "globus login"},
		// Sorted by name, as Python's format_list_of_words lists them.
		{[]string{"transfer.api.globus.org", "auth.globus.org"},
			"Missing logins for Globus Auth and Globus Transfer.", "globus login"},
		{[]string{"transfer.api.globus.org", "12b3a34c-b818-4e5c-87e9-a294f43a845c", "auth.globus.org"},
			"Missing logins for 12b3a34c-b818-4e5c-87e9-a294f43a845c, Globus Auth, and Globus Transfer.", "globus login"},
		{[]string{"524230d7-ea86-4a52-8312-86065a9e0417", "auth.globus.org"},
			"Missing logins for Globus Auth and Globus Timers.", "globus login --scopes auth,timers"},
	} {
		got := MissingLogin(tc.servers...)
		if want := missingLoginText(tc.message, tc.command); got.Message != want {
			t.Errorf("MissingLogin(%q)\n got  %q\n want %q", tc.servers, got.Message, want)
		}
	}
}

func TestRequireLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	err := RequireLogin("p", ServiceAuth, ServiceTransfer, ServiceAuth)
	var missing *errhooks.MissingLoginError
	if !errors.As(err, &missing) || missing.Message != missingLoginText("Missing logins for Globus Auth and Globus Transfer.", "globus login") {
		t.Fatalf("got %#v", err)
	}

	store, err := Store("p")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: "transfer.api.globus.org", AccessToken: "at",
		Scope: "urn:globus:auth:scope:transfer.api.globus.org:all"}); err != nil {
		t.Fatal(err)
	}
	// An Auth token without every Auth login scope is no login, as in
	// Python's has_login.
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: "auth.globus.org", AccessToken: "at",
		Scope: "openid profile email"}); err != nil {
		t.Fatal(err)
	}
	err = RequireLogin("p", ServiceAuth, ServiceTransfer)
	if !errors.As(err, &missing) || missing.Message != missingLoginText("Missing login for Globus Auth.", "globus login") {
		t.Fatalf("got %#v", err)
	}
	if err := RequireLogin("p", ServiceTransfer); err != nil {
		t.Errorf("RequireLogin(transfer) = %v", err)
	}
}

func TestNoStoredTokenIsMissingLoginError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	want := missingLoginText("Missing login for Globus Transfer.", "globus login")
	_, err := TokenFor("p", ServiceTransfer)
	var missing *errhooks.MissingLoginError
	if !errors.As(err, &missing) || missing.Message != want {
		t.Errorf("TokenFor: got %#v", err)
	}
	// Commands wrap ClientConfig's error ("not logged in: %w"); the hooks
	// still find the MissingLoginError.
	_, err = ClientConfig(context.Background(), "p", "", "", ServiceTransfer)
	if !errors.As(fmt.Errorf("not logged in: %w", err), &missing) || missing.Message != want {
		t.Errorf("ClientConfig: got %#v", err)
	}
	_, err = ClientConfig(context.Background(), "p", "", "", ServiceTimers)
	if !errors.As(err, &missing) || missing.Message != missingLoginText("Missing login for Globus Timers.", "globus login --scopes timers") {
		t.Errorf("ClientConfig(timers): got %#v", err)
	}
}

// TestTokenWithoutLoginScopesIsMissingLoginError checks that a client is
// not built from a stored token that lacks one of the service's login
// scopes, as Python's requires_login rejects it.
func TestTokenWithoutLoginScopesIsMissingLoginError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	store, err := Store("p")
	if err != nil {
		t.Fatal(err)
	}
	// An Auth login from before view_identity_set was a login scope.
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: "auth.globus.org", AccessToken: "at",
		Scope: "openid profile email"}); err != nil {
		t.Fatal(err)
	}
	_, err = AuthClientConfig(context.Background(), "p", "", "")
	var missing *errhooks.MissingLoginError
	if !errors.As(err, &missing) || missing.Message != missingLoginText("Missing login for Globus Auth.", "globus login") {
		t.Errorf("AuthClientConfig: got %#v", err)
	}

	scope, _ := Scope(ServiceAuth)
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: "auth.globus.org", AccessToken: "at",
		Scope: scope}); err != nil {
		t.Fatal(err)
	}
	if _, err := AuthClientConfig(context.Background(), "p", "", ""); err != nil {
		t.Errorf("AuthClientConfig with every login scope: %v", err)
	}
}
