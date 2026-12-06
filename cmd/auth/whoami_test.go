// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// TestWhoamiCmd verifies the whoami command is wired correctly.
func TestWhoamiCmd(t *testing.T) {
	cmd := WhoamiCmd()

	if cmd.Use != "whoami" {
		t.Errorf("expected Use %q, got %q", "whoami", cmd.Use)
	}
	if cmd.RunE == nil {
		t.Error("expected RunE to be set")
	}
}

// userinfoDoc is an Auth userinfo response for a token with the
// view_identity_set scope.
const userinfoDoc = `{"sub": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
  "preferred_username": "alice@globusid.org", "name": "Alice", "email": null,
  "identity_provider": "41143743-f3c8-4d60-bbdb-eeecaba85bd9",
  "identity_provider_display_name": "Globus ID", "last_authentication": 1700000000,
  "identity_set": [
    {"sub": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d", "username": "alice@globusid.org", "name": "Alice", "email": "alice@example.org"},
    {"sub": "b5a7ea22-6f0b-4b3b-a1a9-1c6dbf2f8a3e", "username": "0000-0002-1825-0097@orcid.org", "name": "Alice A.", "email": null}]}`

// userinfoNoIdentitySet is the same response for a token without
// view_identity_set.
const userinfoNoIdentitySet = `{"sub": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
  "preferred_username": "alice@globusid.org", "name": "Alice", "email": "alice@example.org"}`

// useUserinfo points whoami at a mock Auth server answering userinfo with
// status and body, and returns the paths requested.
func useUserinfo(t *testing.T, status int, body string) *[]string {
	t.Helper()
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	orig := userInfoConfig
	userInfoConfig = func(context.Context) (*core.Config, error) {
		return &core.Config{BaseURL: srv.URL + "/v2", AccessToken: "auth-token", Scopes: []string{"openid"}}, nil
	}
	t.Cleanup(func() { userInfoConfig = orig })
	return &paths
}

// runWhoami runs whoami with args in format (and -v if verbose) and returns
// stdout, stderr and the error.
func runWhoami(t *testing.T, format string, verbose bool, args ...string) (string, string, error) {
	t.Helper()
	viper.Set("format", format)
	viper.Set("verbose", verbose)
	t.Cleanup(func() {
		viper.Set("format", "")
		viper.Set("verbose", false)
	})
	cmd := WhoamiCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

func TestWhoamiOutputMatchesPython(t *testing.T) {
	t.Setenv("GLOBUS_CLI_FOLD_TABLES", "")
	cases := []struct {
		name    string
		format  string
		verbose bool
		args    []string
		want    string
	}{
		{"username", "text", false, nil, "alice@globusid.org\n"},
		{"record", "text", true, nil, "" +
			"Username: alice@globusid.org\n" +
			"Name:     Alice\n" +
			"ID:       ae2a1750-d274-11e5-b867-e3b7d1e8fa3d\n" +
			"Email:    None\n"},
		{"linked usernames", "text", false, []string{"--linked-identities"},
			"alice@globusid.org\n0000-0002-1825-0097@orcid.org\n"},
		{"linked table", "text", true, []string{"--linked-identities"}, "" +
			"Username                      | Name     | ID                                   | Email            \n" +
			"------------------------------+----------+--------------------------------------+------------------\n" +
			"alice@globusid.org            | Alice    | ae2a1750-d274-11e5-b867-e3b7d1e8fa3d | alice@example.org\n" +
			"0000-0002-1825-0097@orcid.org | Alice A. | b5a7ea22-6f0b-4b3b-a1a9-1c6dbf2f8a3e | None             \n"},
		{"linked json", "json", false, []string{"--linked-identities"}, `[
  {
    "email": "alice@example.org",
    "name": "Alice",
    "sub": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
    "username": "alice@globusid.org"
  },
  {
    "email": null,
    "name": "Alice A.",
    "sub": "b5a7ea22-6f0b-4b3b-a1a9-1c6dbf2f8a3e",
    "username": "0000-0002-1825-0097@orcid.org"
  }
]
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paths := useUserinfo(t, http.StatusOK, userinfoDoc)
			out, errOut, err := runWhoami(t, tc.format, tc.verbose, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output:\n%q\nwant:\n%q", out, tc.want)
			}
			if errOut != "" {
				t.Errorf("unexpected stderr %q", errOut)
			}
			if len(*paths) != 1 || (*paths)[0] != "GET /v2/oauth2/userinfo Bearer auth-token" {
				t.Errorf("requests %v", *paths)
			}
		})
	}
}

func TestWhoamiJSONIsTheUserinfoDocument(t *testing.T) {
	useUserinfo(t, http.StatusOK, userinfoDoc)
	out, _, err := runWhoami(t, "json", false)
	if err != nil {
		t.Fatal(err)
	}
	// Every field Auth returned, keys sorted, nulls kept.
	for _, want := range []string{
		"{\n  \"email\": null,\n  \"identity_provider\": ",
		"\"identity_set\": [\n",
		"\"last_authentication\": 1700000000,\n  \"name\": \"Alice\",\n  \"preferred_username\": \"alice@globusid.org\",\n  \"sub\": ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestWhoamiLinkedIdentitiesWithoutConsent(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		useUserinfo(t, http.StatusOK, userinfoNoIdentitySet)
		out, errOut, err := runWhoami(t, format, false, "--linked-identities")
		if err != nil {
			t.Fatalf("%s: Python succeeds without identity_set: %v", format, err)
		}
		if out != "" || errOut != missingIdentitySet+"\n" {
			t.Errorf("%s: stdout %q, stderr %q", format, out, errOut)
		}
	}

	// Plain whoami does not need identity_set.
	useUserinfo(t, http.StatusOK, userinfoNoIdentitySet)
	if out, _, err := runWhoami(t, "text", false); err != nil || out != "alice@globusid.org\n" {
		t.Errorf("whoami: %q, %v", out, err)
	}
}

func TestWhoamiAuthErrorAsksToLogInAgain(t *testing.T) {
	useUserinfo(t, http.StatusUnauthorized, `{"error": "invalid_token"}`)
	out, _, err := runWhoami(t, "text", false)
	if err == nil || !strings.HasPrefix(err.Error(), "Unable to get user information. Please try logging in again") {
		t.Errorf("expected Python's log-in-again error, got %v", err)
	}
	if out != "" && !strings.HasPrefix(out, "Usage:") {
		t.Errorf("unexpected output %q", out)
	}
}
