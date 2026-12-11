// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// templatedAuth is a mock Globus Auth for the commands that use the
// templated client: it creates instances, grants tokens for an
// authorization code or a refresh token, introspects as a client, lets a
// client delete itself, and revokes tokens. Like Globus Auth, it reports a
// token as active only to the client it was issued to, and refreshes a
// refresh token only for it.
type templatedAuth struct {
	t       *testing.T
	mu      sync.Mutex
	valid   map[string]string // accepted client ID -> secret
	created int
	// issuedTo maps each token to the client it was issued to.
	issuedTo map[string]string
	// introspectedBy and deleted record the authenticated client of each
	// introspection and deletion; revoked records the client of each
	// revocation: its Basic user, or else its client_id form field. granted
	// records the client of each token grant, and codes each code
	// exchanged.
	introspectedBy []string
	deleted        []string
	revoked        []string
	revokedTokens  []string // the token of each revocation
	granted        []string
	codes          []string
	deleteStatus   int
	n              int
	// codeGrants are the other tokens an authorization code grants, after
	// the Auth token: for each, its resource server and scope.
	codeGrants []codeGrant
}

// codeGrant is a token an authorization code grants besides the Auth
// token.
type codeGrant struct{ resourceServer, scope string }

// setupTemplatedAuth isolates HOME, stores a login token, and points Globus
// Auth at a mock server.
func setupTemplatedAuth(t *testing.T) *templatedAuth {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	t.Setenv("GLOBUS_CLIENT_ID", "")
	t.Setenv("GLOBUS_CLIENT_SECRET", "")
	viper.Set("profile", "")
	viper.Set("format", "")
	t.Cleanup(func() {
		viper.Set("profile", "")
		viper.Set("format", "")
	})

	f := &templatedAuth{t: t, valid: map[string]string{"conf-id": "conf-secret"},
		issuedTo: map[string]string{"at-auth": globusauth.DefaultClientID, "rt-auth": globusauth.DefaultClientID}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	orig := globusauth.AuthBaseURL
	globusauth.AuthBaseURL = srv.URL
	t.Cleanup(func() { globusauth.AuthBaseURL = orig })

	origTTY := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTTY })

	// session show looks the session's identities up in Auth.
	origNames := sessionAuthClient
	sessionAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL + "/v2", AccessToken: "lookup-token", Scopes: []string{"openid"}})
	}
	t.Cleanup(func() { sessionAuthClient = origNames })

	// A login made as the native client, before the CLI logged in through
	// its templated client.
	authScope, _ := globusauth.Scope(globusauth.ServiceAuth)
	if err := globusauth.StoreTokens("", time.Now(), globusauth.StoredToken{
		ResourceServer: "auth.globus.org", AccessToken: "at-auth", RefreshToken: "rt-auth",
		Scope: authScope, ExpiresIn: 3600, TokenType: "Bearer",
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

// issueToTemplatedClient makes the stored Auth login one issued to the
// profile's templated client (created now if none is stored), as a login
// through it would, and returns the client's ID.
func (f *templatedAuth) issueToTemplatedClient(t *testing.T) string {
	t.Helper()
	c, err := globusauth.LoginClient(context.Background(), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	authScope, _ := globusauth.Scope(globusauth.ServiceAuth)
	if err := globusauth.StoreIssuedTokens("", c, time.Now(), globusauth.StoredToken{
		ResourceServer: "auth.globus.org", AccessToken: "at-auth", RefreshToken: "rt-auth",
		Scope: authScope, ExpiresIn: 3600, TokenType: "Bearer",
	}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.issuedTo["at-auth"], f.issuedTo["rt-auth"] = c.ID, c.ID
	f.mu.Unlock()
	return c.ID
}

// expireAuthToken makes the stored Auth access token expired.
func expireAuthToken(t *testing.T) {
	t.Helper()
	store, err := globusauth.Store("")
	if err != nil {
		t.Fatal(err)
	}
	td, err := store.Get("auth.globus.org")
	if err != nil || td == nil {
		t.Fatalf("stored Auth token: %v, %v", td, err)
	}
	td.ExpiresAt = time.Now().Add(-time.Minute)
	if err := store.Store(td); err != nil {
		t.Fatal(err)
	}
}

// templatedRecord reads the default profile's templated-client file.
func templatedRecord(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(templatedClientFile(t))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func (f *templatedAuth) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	id, secret, hasBasic := r.BasicAuth()
	accepted := hasBasic && f.valid[id] == secret

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v2/api/clients":
		f.created++
		newID, newSecret := fmt.Sprintf("instance-%d", f.created), fmt.Sprintf("instance-secret-%d", f.created)
		f.valid[newID] = newSecret
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"client": {"id": %q, "client_type": "confidential_client"},
  "included": {"client_credential": {"client": %q, "secret": %q}}}`, newID, newID, newSecret)

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token":
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		client := form.Get("client_id")
		if hasBasic {
			client = id
		}
		f.granted = append(f.granted, client)
		if hasBasic && !accepted {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
			return
		}
		switch form.Get("grant_type") {
		case "refresh_token":
			if f.issuedTo[form.Get("refresh_token")] != client {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error": "invalid_grant"}`)
				return
			}
			f.n++
			at := fmt.Sprintf("at-refreshed-%d", f.n)
			f.issuedTo[at] = client
			_, _ = fmt.Fprintf(w, `{"access_token": %q, "expires_in": 3600, "token_type": "Bearer", "resource_server": "auth.globus.org"}`, at)
		case "authorization_code":
			f.codes = append(f.codes, form.Get("code"))
			f.n++
			at, rt := fmt.Sprintf("at-login-%d", f.n), fmt.Sprintf("rt-login-%d", f.n)
			f.issuedTo[at], f.issuedTo[rt] = client, client
			authScope, _ := globusauth.Scope(globusauth.ServiceAuth)
			var others []string
			for _, g := range f.codeGrants {
				f.n++
				oat, ort := fmt.Sprintf("at-login-%d", f.n), fmt.Sprintf("rt-login-%d", f.n)
				f.issuedTo[oat], f.issuedTo[ort] = client, client
				others = append(others, fmt.Sprintf(`{"access_token": %q, "refresh_token": %q, "expires_in": 3600,
  "token_type": "Bearer", "resource_server": %q, "scope": %q}`, oat, ort, g.resourceServer, g.scope))
			}
			_, _ = fmt.Fprintf(w, `{"access_token": %q, "refresh_token": %q, "expires_in": 3600, "token_type": "Bearer",
  "resource_server": "auth.globus.org", "scope": %q, "other_tokens": [%s]}`, at, rt, authScope, strings.Join(others, ", "))
		default:
			f.t.Errorf("unexpected grant %q", form.Get("grant_type"))
			w.WriteHeader(http.StatusBadRequest)
		}

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token/introspect":
		f.introspectedBy = append(f.introspectedBy, id)
		if !accepted {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		if f.issuedTo[form.Get("token")] != id {
			_, _ = io.WriteString(w, `{"active": false}`)
			return
		}
		_, _ = io.WriteString(w, `{"active": true, "client_id": "`+id+`",
  "username": "alice@globusid.org", "sub": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
  "session_info": {"session_id": "sess-1", "authentications": {
    "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d": {"auth_time": 1700000000, "amr": ["mfa"]}}}}`)

	case r.Method == http.MethodGet && r.URL.Path == "/v2/api/identities":
		_, _ = io.WriteString(w, `{"identities": [{"id": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
  "username": "alice@globusid.org", "status": "used"}]}`)

	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v2/api/clients/"):
		target := strings.TrimPrefix(r.URL.Path, "/v2/api/clients/")
		if f.deleteStatus != 0 {
			w.WriteHeader(f.deleteStatus)
			_, _ = io.WriteString(w, `{"errors": [{"code": "UNAUTHORIZED", "detail": "invalid credentials"}]}`)
			return
		}
		if !accepted || id != target {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
			return
		}
		f.deleted = append(f.deleted, target)
		delete(f.valid, target)
		_, _ = fmt.Fprintf(w, `{"client": {"id": %q}}`, target)

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token/revoke":
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		client := form.Get("client_id")
		if hasBasic {
			if !accepted || client != "" {
				f.t.Errorf("revocation with Basic %q (accepted %v) and client_id %q", id, accepted, client)
			}
			client = id
		}
		f.revoked = append(f.revoked, client)
		f.revokedTokens = append(f.revokedTokens, form.Get("token"))
		w.WriteHeader(http.StatusOK)

	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

// templatedClientFile is the default profile's templated-client file.
func templatedClientFile(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, ".globus-cli", "clients", "default.json")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// run executes cmd with args and returns stdout, stderr and the error.
func run(cmd *cobra.Command, args ...string) (string, string, error) {
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

// assertNoSecret fails if any instance secret appears in the given output.
func assertNoSecret(t *testing.T, outputs ...string) {
	t.Helper()
	for _, s := range outputs {
		if strings.Contains(s, "instance-secret") || strings.Contains(s, "conf-secret") {
			t.Errorf("a client secret was printed: %q", s)
		}
	}
}

func TestSessionShowIntrospectsAsIssuingClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	for i := range 2 {
		out, errOut, err := run(sessionShowCmd())
		if err != nil {
			t.Fatalf("session show #%d: %v", i+1, err)
		}
		if !strings.Contains(out, "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d") || !strings.Contains(out, "alice@globusid.org") {
			t.Errorf("unexpected output %q", out)
		}
		assertNoSecret(t, out, errOut)
	}
	if f.created != 1 {
		t.Errorf("created %d templated clients; want 1, then reused", f.created)
	}
	if strings.Join(f.introspectedBy, ",") != "instance-1,instance-1" {
		t.Errorf("introspected by %v; want the templated client", f.introspectedBy)
	}
}

// TestSessionShowLegacyProfile checks that a login made as the native
// client gets a clear error telling the user to log in again, not an
// empty session, and that nothing is sent to Auth.
func TestSessionShowLegacyProfile(t *testing.T) {
	f := setupTemplatedAuth(t)
	for _, cmd := range []func() *cobra.Command{sessionShowCmd, tokensIntrospectCmd} {
		out, errOut, err := run(errhooks.Install(cmd()))
		var exit *output.ExitStatusError
		if !errors.As(err, &exit) || exit.Status != 4 {
			t.Fatalf("got %v; want exit status 4", err)
		}
		want := "MissingLoginError: Your login cannot be introspected: its tokens were issued to the CLI's native client. " +
			"Log in again to enable introspection.\nPlease run:\n\n  globus login\n"
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr = %q; want %q", errOut, want)
		}
		if strings.Contains(out, "No authenticated identities") || strings.Contains(out, "Active:") {
			t.Errorf("misleading output %q", out)
		}
	}
	if f.created != 0 || len(f.introspectedBy) != 0 || len(f.granted) != 0 {
		t.Errorf("created %d, introspected %v, granted %v; want no request", f.created, f.introspectedBy, f.granted)
	}
}

func TestSessionShowInactiveTokenIsError(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	f.issuedTo["at-auth"] = "revoked"
	for _, args := range [][]string{nil, {"-F", "json"}} {
		viper.Set("format", "")
		if len(args) > 0 {
			viper.Set("format", "json")
		}
		cmd := sessionShowCmd()
		cmd.SilenceUsage = true // as the root command does
		out, errOut, err := run(errhooks.Install(cmd))
		if err == nil {
			t.Fatalf("%v: an inactive token must be an error, got output %q", args, out)
		}
		if out != "" || !strings.Contains(errOut, "MissingLoginError: Globus Auth reports that your Globus Auth token is not active.") ||
			!strings.Contains(errOut, "globus login --force") {
			t.Errorf("%v: stdout %q, stderr %q", args, out, errOut)
		}
	}
}

func TestSessionShowRefreshesExpiredTokenAsIssuingClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	expireAuthToken(t)
	out, _, err := run(sessionShowCmd())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "alice@globusid.org") {
		t.Errorf("unexpected output %q", out)
	}
	if strings.Join(f.granted, ",") != "instance-1" || strings.Join(f.introspectedBy, ",") != "instance-1" {
		t.Errorf("refreshed as %v, introspected by %v; want instance-1", f.granted, f.introspectedBy)
	}
}

func TestTokensIntrospectWithTemplatedClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	out, errOut, err := run(tokensIntrospectCmd())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Active: true", "Username: alice@globusid.org", "Client ID: instance-1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %q", want, out)
		}
	}
	assertNoSecret(t, out, errOut)
	if f.created != 1 || strings.Join(f.introspectedBy, ",") != "instance-1" {
		t.Errorf("created %d, introspected by %v", f.created, f.introspectedBy)
	}
}

func TestTokensIntrospectConfiguredSecretBypassesTemplatedClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	t.Setenv("GLOBUS_CLIENT_ID", "conf-id")
	t.Setenv("GLOBUS_CLIENT_SECRET", "conf-secret")
	f.issuedTo["at-auth"] = "conf-id"
	out, errOut, err := run(tokensIntrospectCmd())
	if err != nil {
		t.Fatal(err)
	}
	assertNoSecret(t, out, errOut)
	if f.created != 0 || strings.Join(f.introspectedBy, ",") != "conf-id" {
		t.Errorf("created %d, introspected by %v; want only conf-id", f.created, f.introspectedBy)
	}
	if exists(templatedClientFile(t)) {
		t.Error("a configured secret must not store a templated client")
	}
}

func TestSessionShowReplacesRejectedTemplatedClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	delete(f.valid, "instance-1") // Globus deleted the instance.

	out, errOut, err := run(sessionShowCmd())
	assertNoSecret(t, out, errOut)
	if f.created != 2 || strings.Join(f.introspectedBy, ",") != "instance-1,instance-2" {
		t.Errorf("created %d, introspected by %v; want one retry with a new instance", f.created, f.introspectedBy)
	}
	// The new instance cannot see the old one's token: an error, not an
	// empty session.
	var mle *errhooks.MissingLoginError
	if !errors.As(err, &mle) || !strings.Contains(mle.Message, "not active") {
		t.Errorf("got %v; want the inactive-token MissingLoginError", err)
	}
	if doc := templatedRecord(t); doc["client_id"] != "instance-2" {
		t.Errorf("stored %v; want instance-2", doc)
	}
}

// TestRefreshRejectedTemplatedClientIsMissingLogin checks that a templated
// client Auth rejects while refreshing is reported as a missing login, and
// forgotten so that the next login creates a new one.
func TestRefreshRejectedTemplatedClientIsMissingLogin(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	delete(f.valid, "instance-1") // Globus deleted the instance.
	_, errOut, err := run(errhooks.Install(RefreshCmd()))
	var exit *output.ExitStatusError
	if !errors.As(err, &exit) || exit.Status != 4 {
		t.Fatalf("got %v; want exit status 4", err)
	}
	if want := "MissingLoginError: Missing login for Globus Auth.\nPlease run:\n\n  globus login\n"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q; want %q", errOut, want)
	}
	if exists(templatedClientFile(t)) {
		t.Error("the rejected templated client must be removed")
	}
}

func TestRefreshCmdUsesIssuingClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := run(RefreshCmd()); err != nil {
		t.Fatal(err)
	}
	f.issueToTemplatedClient(t)
	if _, _, err := run(RefreshCmd()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.granted, ","); got != globusauth.DefaultClientID+",instance-1" {
		t.Errorf("refreshed as %s; want the native client for the legacy login, then instance-1", got)
	}
	td, err := globusauth.TokenFor("", globusauth.ServiceAuth)
	if err != nil {
		t.Fatal(err)
	}
	if f.issuedTo[td.AccessToken] != "instance-1" || td.RefreshToken != "rt-auth" {
		t.Errorf("stored %+v; want the refreshed token", td)
	}
}

func TestTokensRevokeUsesIssuingClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := run(tokensRevokeCmd(), "--type", "refresh"); err != nil {
		t.Fatal(err)
	}
	f.issueToTemplatedClient(t)
	if _, _, err := run(tokensRevokeCmd(), "--type", "access"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.revoked, ","); got != globusauth.DefaultClientID+",instance-1" {
		t.Errorf("revoked as %s; want the native client for the legacy login, then instance-1", got)
	}
}

// TestLoginReplacesLegacyLogin checks that a login made as the native client
// does not count as logged in: login runs again, through the templated
// client, after which it does count.
func TestLoginReplacesLegacyLogin(t *testing.T) {
	f := setupTemplatedAuth(t)
	withStdio(t, "the-code\n")
	if _, _, err := run(LoginCmd(), "--scopes", "auth"); err != nil {
		t.Fatal(err)
	}
	if f.created != 1 || strings.Join(f.granted, ",") != "instance-1" || strings.Join(f.codes, ",") != "the-code" {
		t.Errorf("created %d, granted to %v, codes %v; want a login through instance-1", f.created, f.granted, f.codes)
	}
	td, err := globusauth.TokenFor("", globusauth.ServiceAuth)
	if err != nil {
		t.Fatal(err)
	}
	if f.issuedTo[td.AccessToken] != "instance-1" {
		t.Errorf("stored %+v; want the instance's token", td)
	}
	issued, _ := templatedRecord(t)["issued"].(map[string]any)
	if fmt.Sprint(issued[globusauth.LoginNamespace]) != "[auth.globus.org]" {
		t.Errorf("issued = %v; want the Auth token recorded as the instance's", issued)
	}

	// Now login has nothing to do.
	if _, _, err := run(LoginCmd(), "--scopes", "auth"); err != nil {
		t.Fatal(err)
	}
	if len(f.codes) != 1 {
		t.Errorf("a login through the templated client must be reused, got codes %v", f.codes)
	}

	// And introspection works.
	if _, _, err := run(sessionShowCmd()); err != nil {
		t.Fatalf("session show after login: %v", err)
	}
}

func TestLogoutKeepsTemplatedClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	if _, _, err := run(LogoutCmd()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.revoked, ",") != "instance-1,instance-1" {
		t.Errorf("revoked as %v; want the issuing instance-1 for both tokens", f.revoked)
	}
	if len(f.deleted) != 0 {
		t.Errorf("plain logout deleted %v", f.deleted)
	}
	if !exists(templatedClientFile(t)) {
		t.Error("plain logout must keep the templated client")
	}
	if doc := templatedRecord(t); doc["issued"] != nil {
		t.Errorf("after logout, no token is issued to the templated client; record %v", doc)
	}
}

func TestLogoutRevokesLegacyLoginAsNativeClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := globusauth.TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(LogoutCmd()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.revoked, ",") != globusauth.DefaultClientID+","+globusauth.DefaultClientID {
		t.Errorf("revoked as %v; want the native client, which the legacy tokens were issued to", f.revoked)
	}
}

// TestLogoutYesDeleteClient checks logout --yes --delete-client on a
// terminal: no prompt; the tokens are revoked as the templated client they
// were issued to, which is then deleted as itself and forgotten.
func TestLogoutYesDeleteClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	stdinIsTerminal = func() bool { return true }
	cmd := LogoutCmd()
	cmd.SetIn(strings.NewReader("")) // a prompt would read "no"
	out, errOut, err := run(cmd, "--yes", "--delete-client")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Are you sure") {
		t.Errorf("--yes must skip the prompt, got %q", out)
	}
	if strings.Join(f.revoked, ",") != "instance-1,instance-1" {
		t.Errorf("revoked as %v; want instance-1 for both tokens", f.revoked)
	}
	if strings.Join(f.deleted, ",") != "instance-1" {
		t.Errorf("deleted %v; want instance-1, as itself", f.deleted)
	}
	if exists(templatedClientFile(t)) {
		t.Error("the templated client's credential must be removed")
	}
	if !strings.Contains(out, "Logged out") || !strings.Contains(out, "Deleted the CLI's templated client instance-1") {
		t.Errorf("unexpected output %q", out)
	}
	assertNoSecret(t, out, errOut)
}

func TestLogoutDeleteClientAuthErrorFailsUnlessIgnored(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := globusauth.TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	f.deleteStatus = http.StatusUnauthorized

	out, errOut, err := run(LogoutCmd(), "--delete-client")
	if err == nil || !strings.Contains(err.Error(), "--ignore-errors") {
		t.Fatalf("expected the failed delete to fail logout, got %v", err)
	}
	assertNoSecret(t, out, errOut, err.Error())
	if !exists(templatedClientFile(t)) {
		t.Error("a failed delete must keep the credential so it can be retried")
	}

	out, errOut, err = run(LogoutCmd(), "--delete-client", "--ignore-errors")
	if err != nil {
		t.Fatalf("--ignore-errors should continue: %v", err)
	}
	if !strings.Contains(errOut, "Warning: Failed to delete internal client") {
		t.Errorf("expected a warning, got %q", errOut)
	}
	if exists(templatedClientFile(t)) {
		t.Error("--ignore-errors must remove the credential anyway")
	}
	assertNoSecret(t, out, errOut)
}

func TestLogoutDeleteClientNoneStored(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := run(LogoutCmd(), "--delete-client"); err != nil {
		t.Fatal(err)
	}
	if f.created != 0 || len(f.deleted) != 0 {
		t.Errorf("with no templated client, --delete-client must not call Auth (created %d, deleted %v)", f.created, f.deleted)
	}
}

func TestLogoutDeleteClientSkippedWithConfiguredSecret(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := globusauth.TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GLOBUS_CLIENT_ID", "conf-id")
	t.Setenv("GLOBUS_CLIENT_SECRET", "conf-secret")
	if _, _, err := run(LogoutCmd(), "--delete-client"); err != nil {
		t.Fatal(err)
	}
	if len(f.deleted) != 0 || !exists(templatedClientFile(t)) {
		t.Errorf("a configured client secret must skip the templated client (deleted %v)", f.deleted)
	}
}

func TestLogoutDeleteClientIsHidden(t *testing.T) {
	flag := LogoutCmd().Flags().Lookup("delete-client")
	if flag == nil || !flag.Hidden {
		t.Fatal("logout must have a hidden --delete-client flag")
	}
}

// withStdio replaces standard input with input and standard output with a
// file, for the interactive login flow, until the test ends. The returned
// function reads what was written to standard output.
func withStdio(t *testing.T, input string) func() string {
	t.Helper()
	dir := t.TempDir()
	in, err := os.CreateTemp(dir, "stdin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(dir, "stdout")
	if err != nil {
		t.Fatal(err)
	}
	origIn, origOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	t.Cleanup(func() {
		os.Stdin, os.Stdout = origIn, origOut
		_ = in.Close()
		_ = out.Close()
	})
	return func() string {
		raw, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
}

// TestSessionShowPythonTable checks session show's text output against
// Python's: a Username | ID | Auth Time table, Auth Time in local time as
// strftime("%Y-%m-%d %H:%M %Z"), and "None" for an identity Auth does not
// know; -F json prints the session_info document.
func TestSessionShowPythonTable(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	origZone := sessionZone
	sessionZone = time.FixedZone("CST", -6*60*60)
	t.Cleanup(func() { sessionZone = origZone })

	out, _, err := run(sessionShowCmd())
	if err != nil {
		t.Fatal(err)
	}
	// auth_time 1700000000 is 2023-11-14 22:13:20 UTC, 16:13 CST.
	want := "Username           | ID                                   | Auth Time           \n" +
		"-------------------+--------------------------------------+---------------------\n" +
		"alice@globusid.org | ae2a1750-d274-11e5-b867-e3b7d1e8fa3d | 2023-11-14 16:13 CST\n"
	if out != want {
		t.Errorf("text output mismatch\ngot:  %q\nwant: %q", out, want)
	}

	if got := sessionAuthTime(1700000000); got != "2023-11-14 16:13 CST" {
		t.Errorf("sessionAuthTime = %q", got)
	}

	viper.Set("format", "json")
	out, _, err = run(sessionShowCmd())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"session_id": "sess-1"`) || strings.Contains(out, "Username") {
		t.Errorf("-F json should print session_info, got %q", out)
	}
}

// TestSessionShowUnknownIdentityIsNone checks that an identity Auth does not
// return prints as None, as Python's IdentityMap lookup does.
func TestSessionShowUnknownIdentityIsNone(t *testing.T) {
	f := setupTemplatedAuth(t)
	f.issueToTemplatedClient(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"identities": []}`)
	}))
	t.Cleanup(srv.Close)
	sessionAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL + "/v2", AccessToken: "lookup-token", Scopes: []string{"openid"}})
	}

	out, _, err := run(sessionShowCmd())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\nNone     | ae2a1750-d274-11e5-b867-e3b7d1e8fa3d | ") {
		t.Errorf("unknown identity should print as None, got %q", out)
	}
}
