// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// The identity set in userinfoDoc.
const (
	aliceID    = "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d"
	aliceName  = "alice@globusid.org"
	orcidID    = "b5a7ea22-6f0b-4b3b-a1a9-1c6dbf2f8a3e"
	orcidName  = "0000-0002-1825-0097@orcid.org"
	epilogText = sessionUpdateEpilog + "\n"
)

// sessionLoginCall is one call of the stubbed login flow.
type sessionLoginCall struct {
	clientID string
	scopes   []string
	params   globusauth.SessionParams
}

// setupSessionUpdate isolates HOME, stores an Auth login, answers userinfo
// with status and body, and stubs the login flow (failing it with
// loginErr, if set). It returns the userinfo requests and the login flows
// run.
func setupSessionUpdate(t *testing.T, status int, body string, loginErr error) (*[]string, *[]sessionLoginCall) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	t.Setenv("GLOBUS_CLIENT_ID", "test-client")
	t.Setenv("GLOBUS_CLIENT_SECRET", "")
	viper.Set("profile", "")
	t.Cleanup(func() { viper.Set("profile", "") })
	authScope, _ := globusauth.Scope(globusauth.ServiceAuth)
	storeAuthToken(t, authScope)

	paths := useUserinfo(t, status, body)
	var calls []sessionLoginCall
	orig := sessionLogin
	sessionLogin = func(_ context.Context, _, clientID, _ string, scopes []string, sp *globusauth.SessionParams) ([]string, error) {
		call := sessionLoginCall{clientID: clientID, scopes: scopes}
		if sp != nil {
			call.params = *sp
		}
		calls = append(calls, call)
		return []string{"auth.globus.org"}, loginErr
	}
	t.Cleanup(func() { sessionLogin = orig })
	return paths, &calls
}

// storeAuthToken stores the default profile's Auth token, granted scope
// (none stored if scope is empty).
func storeAuthToken(t *testing.T, scope string) {
	t.Helper()
	store, err := globusauth.Store("")
	if err != nil {
		t.Fatal(err)
	}
	if scope == "" {
		if err := store.Remove("auth.globus.org"); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := globusauth.StoreTokens("", time.Now(), globusauth.StoredToken{
		ResourceServer: "auth.globus.org", AccessToken: "auth-token", RefreshToken: "auth-refresh",
		Scope: scope, ExpiresIn: 3600, TokenType: "Bearer",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSessionUpdateRequiresAuthLogin(t *testing.T) {
	const want = "MissingLoginError: Missing login for Globus Auth.\nPlease run:\n\n  globus login\n\n"
	for _, tc := range []struct {
		name, scope string
	}{
		{"no token", ""},
		// Python's has_login: the token must have every Auth login scope.
		{"no view_identity_set", "openid profile email"},
	} {
		// The login check comes first, as Python's requires_login does,
		// even before usage errors.
		for _, args := range [][]string{{"--all"}, nil} {
			paths, calls := setupSessionUpdate(t, http.StatusOK, userinfoDoc, nil)
			storeAuthToken(t, tc.scope)
			out, errOut, err := runSessionUpdate(t, args...)
			if errOut != want || out != "" || exitStatus(err) != 4 {
				t.Errorf("%s %q: stdout %q, stderr %q, exit status %d", tc.name, args, out, errOut, exitStatus(err))
			}
			if len(*paths) != 0 || len(*calls) != 0 {
				t.Errorf("%s %q: requests %v, login flows %v", tc.name, args, *paths, *calls)
			}
		}
	}
}

// runSessionUpdate runs `globus session update args...` as the CLI does,
// errors reported through the exception hooks, and returns stdout, stderr
// and the error.
func runSessionUpdate(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := &cobra.Command{Use: "globus", SilenceUsage: true}
	root.AddCommand(SessionCmd())
	errhooks.Install(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"session", "update"}, args...))
	err := root.Execute()
	return out.String(), errOut.String(), err
}

// exitStatus returns the exit status err ends the CLI with.
func exitStatus(err error) int {
	var statusErr *output.ExitStatusError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &statusErr):
		return statusErr.Status
	default:
		return 1
	}
}

func TestSessionUpdateModes(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want globusauth.SessionParams
		// deprecated is the deprecated flag used, if any.
		deprecated string
	}{
		{"all", []string{"--all"},
			globusauth.SessionParams{RequiredIdentities: []string{aliceID, orcidID}}, ""},
		{"policies", []string{"--policy", "p1,p2"},
			globusauth.SessionParams{RequiredPolicies: []string{"p1", "p2"}}, ""},
		// IDs first, then the IDs of the usernames, as Python orders them.
		{"ids and usernames", []string{orcidName, aliceID},
			globusauth.SessionParams{RequiredIdentities: []string{aliceID, orcidID}}, ""},
		{"domains", []string{"globusid.org,orcid.org", "x.edu"},
			globusauth.SessionParams{RequiredSingleDomain: []string{"globusid.org,orcid.org", "x.edu"}}, ""},
		{"empty policy is no policy", []string{"--policy", "", "--all"},
			globusauth.SessionParams{RequiredIdentities: []string{aliceID, orcidID}}, ""},
		{"no-local-server", []string{"--no-local-server", "--all"},
			globusauth.SessionParams{RequiredIdentities: []string{aliceID, orcidID}}, ""},
		{"--identity joins the arguments", []string{orcidID, "--identity", aliceName},
			globusauth.SessionParams{RequiredIdentities: []string{orcidID, aliceID}}, "identity"},
		{"--domain is a domain", []string{"--domain", "uchicago.edu"},
			globusauth.SessionParams{RequiredSingleDomain: []string{"uchicago.edu"}}, "domain"},
		{"--mfa alone", []string{"--mfa"},
			globusauth.SessionParams{RequiredMFA: true}, "mfa"},
		{"--mfa with --all", []string{"--mfa", "--all"},
			globusauth.SessionParams{RequiredIdentities: []string{aliceID, orcidID}, RequiredMFA: true}, "mfa"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paths, calls := setupSessionUpdate(t, http.StatusOK, userinfoDoc, nil)
			out, errOut, err := runSessionUpdate(t, tc.args...)
			if err != nil {
				t.Fatalf("%v (stderr %q)", err, errOut)
			}
			if tc.deprecated == "" {
				if out != epilogText {
					t.Errorf("stdout %q, want %q", out, epilogText)
				}
			} else if !strings.HasPrefix(out, "Flag --"+tc.deprecated+" has been deprecated") || !strings.HasSuffix(out, epilogText) {
				// Cobra prints the deprecation warning to stderr; SetOut
				// redirects it here.
				t.Errorf("stdout %q", out)
			}
			if errOut != "" {
				t.Errorf("stderr %q", errOut)
			}
			if len(*paths) != 1 {
				t.Errorf("userinfo requests %v", *paths)
			}
			if len(*calls) != 1 {
				t.Fatalf("login flows %v", *calls)
			}
			want := tc.want
			want.Message = "Authenticate to update your CLI session."
			if got := (*calls)[0].params; !reflect.DeepEqual(got, want) {
				t.Errorf("session params\n got  %+v\n want %+v", got, want)
			}
			if (*calls)[0].clientID != "test-client" {
				t.Errorf("client ID %q", (*calls)[0].clientID)
			}
		})
	}
}

func TestSessionUpdateRequestsLoginScopesAndScopeOptions(t *testing.T) {
	_, calls := setupSessionUpdate(t, http.StatusOK, userinfoDoc, nil)
	if _, errOut, err := runSessionUpdate(t, "--all", "--scope", "s1", "--scope", "s2 s3"); err != nil {
		t.Fatalf("%v (stderr %q)", err, errOut)
	}
	var want []string
	for _, svc := range globusauth.DefaultLoginServices {
		scope, _ := globusauth.Scope(svc)
		want = append(want, strings.Fields(scope)...)
	}
	want = append(want, "s1", "s2 s3")
	got := (*calls)[0].scopes
	if !slices.Equal(got, want) {
		t.Errorf("scopes\n got  %q\n want %q", got, want)
	}
	// As in Python, a full login's scopes, not only Auth's.
	for _, scope := range []string{"openid", "urn:globus:auth:scope:transfer.api.globus.org:all"} {
		if !slices.Contains(got, scope) {
			t.Errorf("scopes %q should include %q", got, scope)
		}
	}
}

func TestSessionUpdateUsageErrors(t *testing.T) {
	const (
		required  = "Either provide IDENTITY values or use the --all or --policy options"
		exclusive = "IDENTITY values, --all, and --policy are all mutually exclusive"
	)
	for _, tc := range []struct {
		args []string
		msg  string
	}{
		{nil, required},
		{[]string{"--policy", ""}, required},
		{[]string{"--scope", "s1"}, required},
		{[]string{"--all", "--policy", "x"}, exclusive},
		{[]string{"foo.org", "--all"}, exclusive},
		{[]string{"foo.org", "--policy", "p"}, exclusive},
		{[]string{aliceID, "--all", "--policy", "p"}, exclusive},
		{[]string{"--identity", aliceName, "--all"}, exclusive},
		{[]string{"--domain", "foo.org", "--policy", "p"}, exclusive},
		{[]string{"--mfa", "--all", "--policy", "p"}, exclusive},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			paths, calls := setupSessionUpdate(t, http.StatusOK, userinfoDoc, nil)
			out, errOut, err := runSessionUpdate(t, tc.args...)
			want := "Usage: globus session update [OPTIONS] [IDENTITY_OR_DOMAIN]...\n\nError: " + tc.msg + "\n"
			if errOut != want {
				t.Errorf("stderr\n got  %q\n want %q", errOut, want)
			}
			if exitStatus(err) != 2 {
				t.Errorf("exit status %d (%v), want 2", exitStatus(err), err)
			}
			if strings.Contains(out, "successfully") {
				t.Errorf("stdout %q", out)
			}
			// Validation comes before any request.
			if len(*paths) != 0 || len(*calls) != 0 {
				t.Errorf("requests %v, login flows %v", *paths, *calls)
			}
		})
	}
}

func TestSessionUpdateDomainsAndUsersAreExclusive(t *testing.T) {
	for _, args := range [][]string{
		{"a@b", "c.org"},
		{aliceID, "c.org"},
		{"--identity", aliceName, "--domain", "c.org"},
	} {
		_, calls := setupSessionUpdate(t, http.StatusOK, userinfoDoc, nil)
		_, errOut, err := runSessionUpdate(t, args...)
		want := "Usage: globus session update [OPTIONS] [IDENTITY_OR_DOMAIN]...\n\n" +
			"Error: domain-type identities and user-type identities are mutually exclusive\n"
		if errOut != want || exitStatus(err) != 2 {
			t.Errorf("%q: stderr %q, exit status %d", args, errOut, exitStatus(err))
		}
		if len(*calls) != 0 {
			t.Errorf("%q: login flows %v", args, *calls)
		}
	}
}

func TestSessionUpdateIdentitiesNotInSet(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		stderr string
	}{
		// IDs are checked first, then usernames.
		{[]string{"zed@x.org", "11111111-1111-1111-1111-111111111111"},
			"'11111111-1111-1111-1111-111111111111' is not in your identity set\n'zed@x.org' is not in your identity set\n"},
		// IDs are compared as given, as Python does.
		{[]string{aliceName, strings.ToUpper(orcidID)},
			"'" + strings.ToUpper(orcidID) + "' is not in your identity set\n"},
		{[]string{"{" + aliceID + "}"}, "'{" + aliceID + "}' is not in your identity set\n"},
		// Usernames are case sensitive.
		{[]string{"Alice@globusid.org"}, "'Alice@globusid.org' is not in your identity set\n"},
	} {
		_, calls := setupSessionUpdate(t, http.StatusOK, userinfoDoc, nil)
		out, errOut, err := runSessionUpdate(t, tc.args...)
		if errOut != tc.stderr {
			t.Errorf("%q: stderr\n got  %q\n want %q", tc.args, errOut, tc.stderr)
		}
		if out != "" || exitStatus(err) != 1 {
			t.Errorf("%q: stdout %q, exit status %d", tc.args, out, exitStatus(err))
		}
		if len(*calls) != 0 {
			t.Errorf("%q: login flows %v", tc.args, *calls)
		}
	}
}

func TestSessionUpdateNeedsIdentitySet(t *testing.T) {
	_, calls := setupSessionUpdate(t, http.StatusOK, userinfoNoIdentitySet, nil)
	_, _, err := runSessionUpdate(t, "--policy", "p")
	if err == nil || err.Error() != missingIdentitySet {
		t.Errorf("got %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("login flows %v", *calls)
	}
}

func TestSessionUpdateUserinfoErrorIsReported(t *testing.T) {
	_, calls := setupSessionUpdate(t, http.StatusUnauthorized,
		`{"errors": [{"code": "UNAUTHORIZED", "status": "401"}], "code": "UNAUTHORIZED"}`, nil)
	_, errOut, err := runSessionUpdate(t, "--all")
	// Python does not catch the AuthAPIError: the hooks report it. (The
	// mock server is not auth.globus.org, so it is a Globus API Error.)
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized || exitStatus(err) != 1 {
		t.Errorf("got %v, exit status %d", err, exitStatus(err))
	}
	if !strings.HasPrefix(errOut, "Globus CLI Error: A Globus API Error Occurred.\n") || !strings.Contains(errOut, "UNAUTHORIZED") {
		t.Errorf("stderr %q", errOut)
	}
	if len(*calls) != 0 {
		t.Errorf("login flows %v", *calls)
	}
}

func TestSessionUpdateLoginFailure(t *testing.T) {
	setupSessionUpdate(t, http.StatusOK, userinfoDoc, errors.New("login: auth code is empty"))
	out, _, err := runSessionUpdate(t, "--all")
	if err == nil || err.Error() != "session update failed: login: auth code is empty" {
		t.Errorf("got %v", err)
	}
	if out != "" {
		t.Errorf("stdout %q", out)
	}
}

func TestSessionUpdateDeprecatedFlags(t *testing.T) {
	cmd := sessionUpdateCmd()
	for _, name := range []string{"identity", "domain", "mfa"} {
		if f := cmd.Flags().Lookup(name); f == nil || f.Deprecated == "" {
			t.Errorf("--%s should be kept, deprecated", name)
		}
	}
	for _, name := range []string{"scope", "policy", "all", "no-local-server"} {
		if f := cmd.Flags().Lookup(name); f == nil || f.Deprecated != "" {
			t.Errorf("--%s should be a current option", name)
		}
	}
}

// TestParseIdentityMatchesPython checks values whose classification
// globus-cli 3.45.0's IdentityType(allow_domains=True) was run on:
// uuid.UUID decides identity IDs.
func TestParseIdentityMatchesPython(t *testing.T) {
	const base = "ae2a1750d27411e5b867e3b7d1e8fa3d"
	uuids := []string{
		"ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
		"AE2A1750-D274-11E5-B867-E3B7D1E8FA3D",
		base,
		"{" + base + "}",
		"{{" + base + "}}",
		"{" + base,
		base + "}",
		"urn:uuid:" + base,
		"uuid:" + base,
		"urn:" + base,
		"urn:uuid:urn:uuid:" + base,
		"uuurn:id:" + base,
		"a-e-2-a-1750d27411e5b867e3b7d1e8fa3d",
		"-" + base + "-",
		"--" + base,
		" " + base[1:],
		base[1:] + " ",
		"\t" + base[1:],
		"\n" + base[1:],
		"\v" + base[1:],
		"\u00A0" + base[1:],
		"\u2003" + base[1:],
		"\u0085" + base[1:],
		"+" + base[1:],
		"+" + strings.Repeat("0", 31),
		"0x" + base[2:],
		"0X" + base[2:],
		"0x_" + base[3:],
		"0_" + base[2:],
		base[:10] + "_" + base[11:],
		" +0x" + base[4:],
		" +0x_" + base[5:],
		"\uFF11" + base[1:],
		"\u0661" + base[1:],
		"{" + base + "}{",
		"}" + base + "{",
		"{-" + base + "-}",
		"{urn:uuid:" + base + "}",
	}
	others := []string{
		"\x1c" + base[1:],
		"\x1f" + base[1:],
		"-" + base[1:],
		"-" + strings.Repeat("0", 31),
		"_" + base[1:],
		base[1:] + "_",
		base[:10] + "__" + base[12:],
		"+_" + base[2:],
		"0x" + strings.Repeat("_", 30),
		"g" + base[1:],
		base[:31],
		base + "0",
		"-{" + base + "}-",
		"",
		"foo.org",
		"globusid.org,orcid.org",
	}
	for _, v := range uuids {
		if got := parseIdentity(v); got.idtype != idtypeIdentity || got.value != v {
			t.Errorf("parseIdentity(%q) = %+v, want an identity ID", v, got)
		}
	}
	for _, v := range others {
		if got := parseIdentity(v); got.idtype != idtypeDomain || got.value != v {
			t.Errorf("parseIdentity(%q) = %+v, want a domain", v, got)
		}
	}
	for _, v := range []string{"x@y", "alice@globusid.org", "@", "a@" + base} {
		if got := parseIdentity(v); got.idtype != idtypeUsername {
			t.Errorf("parseIdentity(%q) = %+v, want a username", v, got)
		}
	}
}

// TestPyIsHexIntMatchesPython checks values Python's int(s, 16) was run on.
func TestPyIsHexIntMatchesPython(t *testing.T) {
	valid := []string{" 0x1 ", "0x1_2", " \t1\n", "\u20001", "1\u3000", "\uFF11", "\U0001D7D9", "\U0001D7E3",
		"\U0001D7CE", "\u0E51", "+0x_1", "0X_1", "0b1", "\u16801", "1\u202F"}
	invalid := []string{"+ 1", " + 1", "0x", "+", "0x ", "0_x1", "0x__1", "1_", "_1", "1__2", "\x1c1", "1\x1c",
		"\u00B2", "\u2460", "\uFF21", "00x1", "0o1", ""}
	for _, v := range valid {
		if !pyIsHexInt(v) {
			t.Errorf("pyIsHexInt(%q) = false, Python parses it", v)
		}
	}
	for _, v := range invalid {
		if pyIsHexInt(v) {
			t.Errorf("pyIsHexInt(%q) = true, Python rejects it", v)
		}
	}
}

// TestDecimalValue checks the digit values Python gives, and that every
// range of unicode.Nd is whole runs of ten digits, as decimalValue assumes.
func TestDecimalValue(t *testing.T) {
	for r, want := range map[rune]byte{'7': 7, '\uFF11': 1, '\u0661': 1, '\u0E51': 1, '\U0001D7CE': 0, '\U0001D7D9': 1, '\U0001D7E3': 1} {
		if got := decimalValue(r); got != want {
			t.Errorf("decimalValue(%q) = %d, want %d", r, got, want)
		}
	}
	for _, rg := range unicode.Nd.R16 {
		if rg.Stride != 1 || (int(rg.Hi)-int(rg.Lo)+1)%10 != 0 {
			t.Errorf("unicode.Nd range %#x-%#x", rg.Lo, rg.Hi)
		}
	}
	for _, rg := range unicode.Nd.R32 {
		if rg.Stride != 1 || (int(rg.Hi)-int(rg.Lo)+1)%10 != 0 {
			t.Errorf("unicode.Nd range %#x-%#x", rg.Lo, rg.Hi)
		}
	}
}
