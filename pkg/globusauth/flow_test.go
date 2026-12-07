// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// withStdio replaces standard input with input and standard output with a
// file, for the interactive login flows, until the test ends. The returned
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

// authorizeURL returns the authorization URL printed in out.
func authorizeURL(t *testing.T, out string) *url.URL {
	t.Helper()
	prefix := AuthBaseURL + "/v2/oauth2/authorize?"
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, prefix) {
			u, err := url.Parse(line)
			if err != nil {
				t.Fatal(err)
			}
			return u
		}
	}
	t.Fatalf("no authorization URL in %q", out)
	return nil
}

// issuedList returns the resource servers the stored templated-client
// record lists as issued in namespace.
func issuedList(t *testing.T, namespace string) []string {
	t.Helper()
	rec, err := loadTemplatedClient("")
	if err != nil || rec == nil {
		t.Fatalf("templated client record: %v, %v", rec, err)
	}
	return rec.Issued[namespace]
}

func TestLoginThroughTemplatedClient(t *testing.T) {
	f := newFakeAuth(t)
	output := withStdio(t, "\nthe-code\n")
	if err := Login(context.Background(), "", "", "", ServiceAuth, ServiceTransfer); err != nil {
		t.Fatal(err)
	}
	if len(f.templates) != 1 || f.templates[0] != DefaultClientID {
		t.Fatalf("instances created from %v; want one from the native client", f.templates)
	}

	// The authorize URL is Python's confidential-client link flow.
	out := output()
	for _, want := range []string{"Please authenticate with Globus here:\n------------------------------------\n",
		"Enter the resulting Authorization Code here: "} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %q", want, out)
		}
	}
	q := authorizeURL(t, out).Query()
	redirect := AuthBaseURL + "/v2/web/auth-code"
	for k, want := range map[string]string{
		"client_id": "instance-1", "redirect_uri": redirect, "response_type": "code",
		"access_type": "offline", "prompt": "login", "state": "_default",
	} {
		if got := q.Get(k); got != want {
			t.Errorf("authorize URL %s = %q, want %q", k, got, want)
		}
	}
	for _, k := range []string{"code_challenge", "code_challenge_method"} {
		if q.Has(k) {
			t.Errorf("a confidential client sends no PKCE %s", k)
		}
	}
	authScope, _ := Scope(ServiceAuth)
	transferScope, _ := Scope(ServiceTransfer)
	if got, want := q.Get("scope"), authScope+" "+transferScope; got != want {
		t.Errorf("scope = %q, want %q", got, want)
	}
	assertNoSecretIn(t, out)

	// The code is exchanged as the instance, with Basic auth.
	if len(f.tokenRequests) != 1 {
		t.Fatalf("token requests %+v; want one exchange", f.tokenRequests)
	}
	ex := f.tokenRequests[0]
	if !ex.hasBasic || ex.user != "instance-1" || ex.pass != "instance-secret-1" {
		t.Errorf("exchange authenticated as %q (Basic %v); want instance-1", ex.user, ex.hasBasic)
	}
	want := url.Values{"grant_type": {"authorization_code"}, "code": {"the-code"}, "redirect_uri": {redirect}}
	if ex.form.Encode() != want.Encode() {
		t.Errorf("exchange form = %v, want %v", ex.form, want)
	}

	// The tokens are stored, and recorded as issued to the instance.
	for _, svc := range []Service{ServiceAuth, ServiceTransfer} {
		td, err := TokenFor("", svc)
		if err != nil {
			t.Fatal(err)
		}
		if f.issuedTo[td.AccessToken] != "instance-1" || f.issuedTo[td.RefreshToken] != "instance-1" {
			t.Errorf("%s: stored %+v; want tokens issued to instance-1", svc, td)
		}
	}
	if got := issuedList(t, LoginNamespace); !slices.Equal(got, []string{"auth.globus.org", "transfer.api.globus.org"}) {
		t.Errorf("issued = %v", got)
	}
	issuer, err := IssuingClient("", LoginNamespace, "transfer.api.globus.org", "", "")
	if err != nil || issuer.ID != "instance-1" || !issuer.Templated {
		t.Errorf("IssuingClient = %+v, %v; want instance-1", issuer, err)
	}
	if !HasReusableLogin("", "", ServiceAuth, ServiceTransfer) {
		t.Error("after a login through the templated client, login should be reusable")
	}
}

func TestLoginWithConfiguredSecretUsesConfiguredClient(t *testing.T) {
	f := newFakeAuth(t)
	// A record from an earlier login through the templated client.
	c := issueToTemplatedClient(t, ServiceAuth, ServiceGroups)
	output := withStdio(t, "the-code\n")
	if err := Login(context.Background(), "", "conf-id", "conf-secret", ServiceAuth); err != nil {
		t.Fatal(err)
	}
	if len(f.templates) != 1 {
		t.Errorf("a configured secret must not create a templated client")
	}
	out := output()
	q := authorizeURL(t, out).Query()
	if q.Get("client_id") != "conf-id" || q.Get("code_challenge") == "" {
		t.Errorf("authorize URL query %v; want the configured client, with PKCE, as before", q)
	}
	assertNoSecretIn(t, out)
	if len(f.tokenRequests) != 1 {
		t.Fatalf("token requests %+v; want one exchange", f.tokenRequests)
	}
	ex := f.tokenRequests[0]
	if ex.hasBasic || ex.form.Get("client_id") != "conf-id" || ex.form.Get("client_secret") != "conf-secret" ||
		ex.form.Get("code_verifier") == "" || ex.form.Get("code") != "the-code" {
		t.Errorf("exchange = %+v; want the configured client's credentials in the form, as before", ex)
	}
	// The new Auth token is the configured client's; Groups' still the
	// instance's.
	if got := issuedList(t, LoginNamespace); !slices.Equal(got, []string{"groups.api.globus.org"}) {
		t.Errorf("issued = %v; want only Groups left", got)
	}
	if issuer, _ := IssuingClient("", LoginNamespace, "auth.globus.org", "conf-id", "conf-secret"); issuer.ID != "conf-id" {
		t.Errorf("Auth issuer = %+v; want conf-id", issuer)
	}
	if issuer, _ := IssuingClient("", LoginNamespace, "groups.api.globus.org", "conf-id", "conf-secret"); issuer != c {
		t.Errorf("Groups issuer = %+v; want %+v", issuer, c)
	}
}

func TestSessionLoginSendsSessionParams(t *testing.T) {
	newFakeAuth(t)
	output := withStdio(t, "the-code\n")
	sp := &SessionParams{RequiredIdentities: []string{"id-1", "id-2"}, RequiredPolicies: []string{"pol-1"}, Message: "Hello"}
	stored, err := SessionLogin(context.Background(), "", "", "", []string{"openid", "extra"}, sp)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stored, []string{"auth.globus.org", "transfer.api.globus.org"}) {
		t.Errorf("stored %v", stored)
	}
	q := authorizeURL(t, output()).Query()
	for k, want := range map[string]string{
		"client_id": "instance-1", "scope": "openid extra", "prompt": "login",
		"session_required_identities": "id-1,id-2", "session_required_policies": "pol-1", "session_message": "Hello",
	} {
		if got := q.Get(k); got != want {
			t.Errorf("authorize URL %s = %q, want %q", k, got, want)
		}
	}
}

func TestLoginRejectsEmptyCode(t *testing.T) {
	f := newFakeAuth(t)
	withStdio(t, "\n  \n")
	if err := Login(context.Background(), "", "", ""); err == nil || !strings.Contains(err.Error(), "no authorization code") {
		t.Fatalf("got %v; want a missing-code error", err)
	}
	if len(f.tokenRequests) != 0 {
		t.Error("no code must not be exchanged")
	}
}

func TestScopedConsentThroughTemplatedClient(t *testing.T) {
	f := newFakeAuth(t)
	f.grants = []string{"ep-1"}
	withStdio(t, "the-code\nsecond-code\n")
	ctx := context.Background()
	cfg, err := ScopedClientConfigWithNamespace(ctx, "", "", "", "ep-1", "scope-ep-1", "ns-ep", true)
	if err != nil {
		t.Fatal(err)
	}
	if ex := f.tokenRequests[0]; ex.user != "instance-1" {
		t.Errorf("consent exchanged as %q; want instance-1", ex.user)
	}
	header, err := cfg.Authorizer.GetAuthorizationHeader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if token := strings.TrimPrefix(header, "Bearer "); f.issuedTo[token] != "instance-1" {
		t.Errorf("authorized with %q; want the consent's token", header)
	}
	if got := issuedList(t, "ns-ep"); !slices.Equal(got, []string{"ep-1"}) {
		t.Errorf("issued in ns-ep = %v", got)
	}
	if got := issuedList(t, LoginNamespace); len(got) != 0 {
		t.Errorf("a scoped consent must not mark login tokens, got %v", got)
	}

	// The policy re-consent also runs through the instance.
	f.tokenRequests = nil
	if _, err := ScopedSessionConsentConfig(ctx, "", "", "", "ep-1", "scope-ep-1", "ns-ep",
		&SessionParams{RequiredPolicies: []string{"pol-1"}}); err != nil {
		t.Fatal(err)
	}
	if len(f.tokenRequests) != 1 || f.tokenRequests[0].user != "instance-1" || f.tokenRequests[0].form.Get("code") != "second-code" {
		t.Errorf("token requests %+v; want one exchange of the second code as instance-1", f.tokenRequests)
	}
}

func TestRefreshUsesIssuingClient(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()
	expired := time.Now().Add(-time.Minute)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", expired)
	storeLoginToken(t, ServiceTransfer, "at-transfer", "rt-transfer", expired)
	c := issueToTemplatedClient(t, ServiceAuth) // Transfer's is a legacy login
	f.issuedTo["rt-auth"], f.issuedTo["rt-transfer"] = c.ID, DefaultClientID

	for _, svc := range []Service{ServiceAuth, ServiceTransfer} {
		authz, err := Authorizer(ctx, "", "", "", svc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := authz.GetAuthorizationHeader(ctx); err != nil {
			t.Fatalf("%s: %v", svc, err)
		}
	}
	if len(f.tokenRequests) != 2 {
		t.Fatalf("token requests %+v; want two refreshes", f.tokenRequests)
	}
	inst, native := f.tokenRequests[0], f.tokenRequests[1]
	if !inst.hasBasic || inst.user != "instance-1" || inst.form.Has("client_id") || inst.form.Get("refresh_token") != "rt-auth" {
		t.Errorf("Auth refresh = %+v; want Basic instance-1, as Python's confidential client", inst)
	}
	if native.authorizationHdr != "" || native.form.Get("client_id") != DefaultClientID || native.form.Get("refresh_token") != "rt-transfer" {
		t.Errorf("Transfer refresh = %+v; want the native client's client_id and no credentials", native)
	}

	// The refreshed tokens are stored.
	for _, svc := range []Service{ServiceAuth, ServiceTransfer} {
		td, err := TokenFor("", svc)
		if err != nil {
			t.Fatal(err)
		}
		if td.IsExpired() || !strings.HasPrefix(td.AccessToken, "at-") || f.issuedTo[td.AccessToken] == "" {
			t.Errorf("%s: stored %+v; want the refreshed token", svc, td)
		}
	}
}

func TestRefreshStoredTokenRejectedTemplatedClientIsMissingLogin(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()
	storeLoginToken(t, ServiceTransfer, "at-transfer", "rt-transfer", time.Now().Add(-time.Minute))
	c := issueToTemplatedClient(t, ServiceTransfer)
	f.issuedTo["rt-transfer"] = c.ID
	delete(f.valid, c.ID) // Globus deleted the instance.

	authz, err := Authorizer(ctx, "", "", "", ServiceTransfer)
	if err != nil {
		t.Fatal(err)
	}
	_, err = authz.GetAuthorizationHeader(ctx)
	var mle *errhooks.MissingLoginError
	if !errors.As(err, &mle) || mle.Message != "Missing login for Globus Transfer.\nPlease run:\n\n  globus login\n" {
		t.Fatalf("got %v; want Python's MissingLoginError for Transfer", err)
	}
	if path, _ := templatedClientPath(""); fileExists(path) {
		t.Error("the rejected templated client must be forgotten, so login creates a new one")
	}

	// The next login creates a new instance.
	withStdio(t, "the-code\n")
	if err := Login(ctx, "", "", "", ServiceTransfer); err != nil {
		t.Fatal(err)
	}
	if len(f.templates) != 2 {
		t.Errorf("created %d instances; want a new one", len(f.templates))
	}
}

func TestHasReusableLogin(t *testing.T) {
	newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	if HasReusableLogin("", "", ServiceAuth) {
		t.Error("a login made as the native client must not be reusable without a secret")
	}
	if !HasReusableLogin("", "conf-secret", ServiceAuth) {
		t.Error("with a configured secret, a stored login is reusable, as before")
	}
	issueToTemplatedClient(t, ServiceAuth)
	if !HasReusableLogin("", "", ServiceAuth) {
		t.Error("a login through the templated client is reusable")
	}
	if HasReusableLogin("", "", ServiceAuth, ServiceTransfer) {
		t.Error("a missing Transfer login is not reusable")
	}
}

func TestRemoveStoredTokenForgetsIssuer(t *testing.T) {
	newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	storeLoginToken(t, ServiceTransfer, "at-transfer", "rt-transfer", time.Now().Add(time.Hour))
	issueToTemplatedClient(t, ServiceAuth, ServiceTransfer)
	if err := RemoveStoredToken("", LoginNamespace, "auth.globus.org"); err != nil {
		t.Fatal(err)
	}
	if _, err := TokenFor("", ServiceAuth); err == nil {
		t.Error("the Auth token must be removed")
	}
	if got := issuedList(t, LoginNamespace); !slices.Equal(got, []string{"transfer.api.globus.org"}) {
		t.Errorf("issued = %v; want only Transfer", got)
	}
}

// assertNoSecretIn fails if a client secret appears in s.
func assertNoSecretIn(t *testing.T, s string) {
	t.Helper()
	if strings.Contains(s, "instance-secret") || strings.Contains(s, "conf-secret") {
		t.Errorf("a client secret was printed: %q", s)
	}
}
