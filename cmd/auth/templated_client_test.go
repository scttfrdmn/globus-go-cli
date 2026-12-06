// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// templatedAuth is a mock Globus Auth for the commands that use the
// templated client: it creates instances, introspects as a client, lets a
// client delete itself, and revokes tokens.
type templatedAuth struct {
	t       *testing.T
	mu      sync.Mutex
	valid   map[string]string // accepted client ID -> secret
	created int
	// introspectedBy and deleted record the authenticated client of each
	// introspection and deletion; revoked records each revoked token's
	// client_id form field ("" for Basic auth).
	introspectedBy []string
	deleted        []string
	revoked        []string
	deleteStatus   int
}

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

	f := &templatedAuth{t: t, valid: map[string]string{"conf-id": "conf-secret"}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	orig := globusauth.AuthBaseURL
	globusauth.AuthBaseURL = srv.URL
	t.Cleanup(func() { globusauth.AuthBaseURL = orig })

	origTTY := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTTY })

	if err := globusauth.StoreTokens("", time.Now(), globusauth.StoredToken{
		ResourceServer: "auth.globus.org", AccessToken: "at-auth", RefreshToken: "rt-auth",
		Scope: "openid profile email", ExpiresIn: 3600, TokenType: "Bearer",
	}); err != nil {
		t.Fatal(err)
	}
	return f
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

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token/introspect":
		f.introspectedBy = append(f.introspectedBy, id)
		if !accepted {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
			return
		}
		_, _ = io.WriteString(w, `{"active": true, "client_id": "`+globusauth.DefaultClientID+`",
  "username": "alice@globusid.org", "sub": "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d",
  "session_info": {"session_id": "sess-1", "authentications": {
    "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d": {"auth_time": 1700000000, "amr": ["mfa"]}}}}`)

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
		f.revoked = append(f.revoked, form.Get("client_id"))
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

func TestSessionShowCreatesTemplatedClientOnce(t *testing.T) {
	f := setupTemplatedAuth(t)
	for i := range 2 {
		out, errOut, err := run(sessionShowCmd())
		if err != nil {
			t.Fatalf("session show #%d: %v", i+1, err)
		}
		if !strings.Contains(out, "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d") || !strings.Contains(out, "sess-1") {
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
	if !exists(templatedClientFile(t)) {
		t.Error("the templated client was not stored")
	}
}

func TestTokensIntrospectWithTemplatedClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	out, errOut, err := run(tokensIntrospectCmd())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Active: true", "Username: alice@globusid.org", "Client ID: " + globusauth.DefaultClientID} {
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
	if _, _, err := globusauth.TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	delete(f.valid, "instance-1") // Globus deleted the unused instance.

	out, errOut, err := run(sessionShowCmd())
	if err != nil {
		t.Fatalf("session show should retry with a new instance: %v", err)
	}
	assertNoSecret(t, out, errOut)
	if f.created != 2 || strings.Join(f.introspectedBy, ",") != "instance-1,instance-2" {
		t.Errorf("created %d, introspected by %v", f.created, f.introspectedBy)
	}
	raw, err := os.ReadFile(templatedClientFile(t))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]string
	if err := json.Unmarshal(raw, &doc); err != nil || doc["client_id"] != "instance-2" {
		t.Errorf("stored %s; want instance-2", raw)
	}
}

func TestLogoutKeepsTemplatedClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := globusauth.TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(LogoutCmd()); err != nil {
		t.Fatal(err)
	}
	if len(f.deleted) != 0 {
		t.Errorf("plain logout deleted %v", f.deleted)
	}
	if !exists(templatedClientFile(t)) {
		t.Error("plain logout must keep the templated client")
	}
}

func TestLogoutDeleteClient(t *testing.T) {
	f := setupTemplatedAuth(t)
	if _, _, err := globusauth.TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := run(LogoutCmd(), "--delete-client")
	if err != nil {
		t.Fatal(err)
	}
	// Tokens are still revoked as the native client.
	if strings.Join(f.revoked, ",") != globusauth.DefaultClientID+","+globusauth.DefaultClientID {
		t.Errorf("revocations sent client_id %v; want the native client for both tokens", f.revoked)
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
