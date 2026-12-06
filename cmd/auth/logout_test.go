// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

type revokeCall struct {
	form     url.Values
	user     string
	pass     string
	hasBasic bool
}

// setupLogout isolates HOME, stores tokens in two namespaces, and points
// revocation at a mock Auth server answering with status.
func setupLogout(t *testing.T, status int) (*[]revokeCall, *sync.Mutex) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	t.Setenv("GLOBUS_CLIENT_ID", "")
	t.Setenv("GLOBUS_CLIENT_SECRET", "")
	viper.Set("profile", "")
	t.Cleanup(func() { viper.Set("profile", "") })

	var mu sync.Mutex
	var calls []revokeCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/oauth2/token/revoke" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q", ct)
		}
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		user, pass, ok := r.BasicAuth()
		mu.Lock()
		calls = append(calls, revokeCall{form: form, user: user, pass: pass, hasBasic: ok})
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	orig := globusauth.AuthBaseURL
	globusauth.AuthBaseURL = srv.URL
	t.Cleanup(func() { globusauth.AuthBaseURL = orig })

	origTTY := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTTY })

	for ns, td := range map[string]*tokenstorage.TokenData{
		"globus-cli":                 {ResourceServer: "transfer.api.globus.org", AccessToken: "at-transfer", RefreshToken: "rt-transfer"},
		"globus-cli-manage-projects": {ResourceServer: "auth.globus.org", AccessToken: "at-projects"},
	} {
		store, err := globusauth.NamespaceStore("", ns)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Store(td); err != nil {
			t.Fatal(err)
		}
	}
	return &calls, &mu
}

func runLogout(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := LogoutCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

func remainingTokens(t *testing.T) int {
	t.Helper()
	namespaces, err := globusauth.TokenNamespaces("")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ns := range namespaces {
		store, _ := globusauth.NamespaceStore("", ns)
		all, _ := store.GetAll()
		n += len(all)
	}
	return n
}

func TestLogoutRevokesAllNamespacesAsNativeClient(t *testing.T) {
	calls, _ := setupLogout(t, http.StatusOK)
	out, _, err := runLogout(t)
	if err != nil {
		t.Fatalf("logout failed: %v", err)
	}
	if len(*calls) != 3 {
		t.Fatalf("expected 3 revocations (2 login + 1 manage_projects), got %d", len(*calls))
	}
	revoked := map[string]bool{}
	for _, c := range *calls {
		revoked[c.form.Get("token")] = true
		if c.hasBasic {
			t.Errorf("native client must not use Basic auth (got user %q)", c.user)
		}
		if c.form.Get("client_id") != globusauth.DefaultClientID {
			t.Errorf("native client must send client_id in the body, got %q", c.form.Get("client_id"))
		}
	}
	for _, tok := range []string{"at-transfer", "rt-transfer", "at-projects"} {
		if !revoked[tok] {
			t.Errorf("token %s not revoked", tok)
		}
	}
	if n := remainingTokens(t); n != 0 {
		t.Errorf("%d tokens left on disk", n)
	}
	if !strings.Contains(out, "2 resource server(s)") {
		t.Errorf("unexpected output %q", out)
	}
}

func TestLogoutConfidentialClientUsesBasicAuth(t *testing.T) {
	calls, _ := setupLogout(t, http.StatusOK)
	t.Setenv("GLOBUS_CLIENT_ID", "conf-id")
	t.Setenv("GLOBUS_CLIENT_SECRET", "conf-secret")
	if _, _, err := runLogout(t); err != nil {
		t.Fatal(err)
	}
	for _, c := range *calls {
		if !c.hasBasic || c.user != "conf-id" || c.pass != "conf-secret" {
			t.Errorf("expected Basic conf-id:conf-secret, got %v %q:%q", c.hasBasic, c.user, c.pass)
		}
		if c.form.Get("client_id") != "" {
			t.Errorf("confidential client should not send client_id in the body")
		}
	}
}

func TestLogoutWarnsOnRevokeErrorButRemovesTokens(t *testing.T) {
	setupLogout(t, http.StatusBadRequest)
	_, errOut, err := runLogout(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut, "Warning: failed to revoke") {
		t.Errorf("expected a warning, got %q", errOut)
	}
	if n := remainingTokens(t); n != 0 {
		t.Errorf("%d tokens left on disk", n)
	}
}

// TestLogoutServerErrorIsNotRetried checks that each token is revoked with a
// single request, and that a 5xx answer is a warning rather than a network
// failure that cancels logout.
func TestLogoutServerErrorIsNotRetried(t *testing.T) {
	calls, _ := setupLogout(t, http.StatusServiceUnavailable)
	_, errOut, err := runLogout(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 3 {
		t.Errorf("expected one request per token (3), got %d", len(*calls))
	}
	if !strings.Contains(errOut, "Warning: failed to revoke") || !strings.Contains(errOut, "503") {
		t.Errorf("expected a 503 warning, got %q", errOut)
	}
	if n := remainingTokens(t); n != 0 {
		t.Errorf("%d tokens left on disk", n)
	}
}

func TestLogoutNetworkErrorCancelsUnlessIgnored(t *testing.T) {
	setupLogout(t, http.StatusOK)
	globusauth.AuthBaseURL = "http://127.0.0.1:1" // nothing listens here

	if _, _, err := runLogout(t); err == nil || !strings.Contains(err.Error(), "logout is cancelled") {
		t.Fatalf("expected cancellation on network error, got %v", err)
	}
	if n := remainingTokens(t); n != 2 {
		t.Errorf("tokens must be kept when revocation cannot reach Auth; %d left", n)
	}

	_, errOut, err := runLogout(t, "--ignore-errors")
	if err != nil {
		t.Fatalf("--ignore-errors should continue: %v", err)
	}
	if !strings.Contains(errOut, "Warning") {
		t.Errorf("expected warnings, got %q", errOut)
	}
	if n := remainingTokens(t); n != 0 {
		t.Errorf("%d tokens left after --ignore-errors", n)
	}
}

func TestLogoutNoTokens(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	out, _, err := runLogout(t, "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "already logged out") {
		t.Errorf("unexpected output %q", out)
	}
}

func TestLogoutPromptDeclined(t *testing.T) {
	setupLogout(t, http.StatusOK)
	stdinIsTerminal = func() bool { return true }
	cmd := LogoutCmd()
	cmd.SetIn(strings.NewReader("n\n"))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected abort when the prompt is declined")
	}
	if n := remainingTokens(t); n != 2 {
		t.Errorf("declined logout must not remove tokens; %d left", n)
	}
}
