// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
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
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// fakeAuth is a mock Globus Auth serving the calls the templated client
// makes: creating a native app instance, the token grants (authorization
// code and refresh), introspecting a token as a client, and a client
// deleting itself. Like Globus Auth, it reports a token as active only to
// the client it was issued to, and refreshes a refresh token only for it.
type fakeAuth struct {
	t  *testing.T
	mu sync.Mutex
	// valid maps each client ID Auth accepts to its secret.
	valid map[string]string
	// templates records the template_id of each instance created.
	templates []string
	// createdWithAuth counts create requests that carried an Authorization
	// header (a native app must send none).
	createdWithAuth int
	// introspectedBy records the client that authenticated each
	// introspection, accepted or not.
	introspectedBy []string
	// deleted records each client deleted.
	deleted []string
	// deleteStatus, if set, is the answer to every delete.
	deleteStatus int
	// rejectInstances makes Auth reject every instance's credentials.
	rejectInstances bool
	// issuedTo maps each token Auth issued to the client it issued it to.
	issuedTo map[string]string
	// grants lists the resource servers an authorization code grants
	// tokens for, the first as the primary token.
	grants []string
	// grantScopes, if it has a resource server, is the scope granted for
	// it instead of grantScope's.
	grantScopes map[string]string
	// tokenRequests records each token grant request.
	tokenRequests []tokenRequest
	n             int
}

// tokenRequest is a request to the token endpoint: its form, and its Basic
// credentials if any.
type tokenRequest struct {
	form             url.Values
	user, pass       string
	hasBasic         bool
	authorizationHdr string
}

// grantScope is the scope the fake grants for resourceServer.
func grantScope(resourceServer string) string {
	if svc, ok := serviceOf(resourceServer); ok {
		return registry[svc].scope
	}
	return "scope-" + resourceServer
}

// token returns a token response document for resourceServer, issued to
// client, with other_tokens (already encoded) if not empty.
func (f *fakeAuth) token(client, resourceServer, otherTokens string) string {
	f.n++
	at, rt := fmt.Sprintf("at-%d", f.n), fmt.Sprintf("rt-%d", f.n)
	f.issuedTo[at], f.issuedTo[rt] = client, client
	scope, ok := f.grantScopes[resourceServer]
	if !ok {
		scope = grantScope(resourceServer)
	}
	doc := fmt.Sprintf(`{"access_token": %q, "refresh_token": %q, "expires_in": 3600, "token_type": "Bearer",
  "resource_server": %q, "scope": %q`, at, rt, resourceServer, scope)
	if otherTokens != "" {
		doc += `, "other_tokens": [` + otherTokens + `]`
	}
	return doc + "}"
}

// newFakeAuth isolates HOME and points AuthBaseURL at a fresh fakeAuth that
// accepts the confidential client conf-id:conf-secret.
func newFakeAuth(t *testing.T) *fakeAuth {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	f := &fakeAuth{t: t, valid: map[string]string{"conf-id": "conf-secret"}, issuedTo: map[string]string{},
		grants: []string{"auth.globus.org", "transfer.api.globus.org"}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	orig := AuthBaseURL
	AuthBaseURL = srv.URL
	t.Cleanup(func() { AuthBaseURL = orig })
	return f
}

// accepts reports whether Basic credentials id:secret are accepted.
func (f *fakeAuth) accepts(id, secret string, ok bool) bool {
	if !ok || f.valid[id] != secret {
		return false
	}
	return id == "conf-id" || !f.rejectInstances
}

func (f *fakeAuth) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	id, secret, hasBasic := r.BasicAuth()

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v2/api/clients":
		if r.Header.Get("Authorization") != "" {
			f.createdWithAuth++
		}
		var body struct {
			Client struct {
				Name       string `json:"name"`
				TemplateID string `json:"template_id"`
			} `json:"client"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Errorf("create body: %v", err)
		}
		if body.Client.Name != TemplatedClientName {
			f.t.Errorf("instance name = %q, want %q", body.Client.Name, TemplatedClientName)
		}
		f.templates = append(f.templates, body.Client.TemplateID)
		n := len(f.templates)
		newID, newSecret := fmt.Sprintf("instance-%d", n), fmt.Sprintf("instance-secret-%d", n)
		f.valid[newID] = newSecret
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"client": {"id": %q, "name": %q, "client_type": "confidential_client",
  "public_client": false, "parent_client": %q},
  "included": {"client_credential": {"id": "cred-%d", "name": "Auto-created at client creation",
  "client": %q, "secret": %q}}}`, newID, TemplatedClientName, body.Client.TemplateID, n, newID, newSecret)

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token":
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		f.tokenRequests = append(f.tokenRequests, tokenRequest{form: form, user: id, pass: secret, hasBasic: hasBasic,
			authorizationHdr: r.Header.Get("Authorization")})
		client := form.Get("client_id")
		if hasBasic {
			if !f.accepts(id, secret, true) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
				return
			}
			client = id
		} else if form.Get("client_secret") != "" {
			if f.valid[client] != form.Get("client_secret") {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
				return
			}
		}
		switch form.Get("grant_type") {
		case "authorization_code":
			var others []string
			for _, rs := range f.grants[1:] {
				others = append(others, f.token(client, rs, ""))
			}
			_, _ = io.WriteString(w, f.token(client, f.grants[0], strings.Join(others, ", ")))
		case "refresh_token":
			if f.issuedTo[form.Get("refresh_token")] != client {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error": "invalid_grant"}`)
				return
			}
			f.n++
			at := fmt.Sprintf("at-%d", f.n)
			f.issuedTo[at] = client
			_, _ = fmt.Fprintf(w, `{"access_token": %q, "expires_in": 3600, "token_type": "Bearer"}`, at)
		default:
			f.t.Errorf("unexpected grant %q", form.Get("grant_type"))
			w.WriteHeader(http.StatusBadRequest)
		}

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token/introspect":
		f.introspectedBy = append(f.introspectedBy, id)
		if !f.accepts(id, secret, hasBasic) {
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
		_, _ = io.WriteString(w, `{"active": true, "client_id": "`+id+`", "sub": "user-1",
  "session_info": {"session_id": "sess-1", "authentications": {"user-1": {"auth_time": 1700000000, "amr": ["mfa"]}}}}`)

	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v2/api/clients/"):
		target := strings.TrimPrefix(r.URL.Path, "/v2/api/clients/")
		if f.deleteStatus != 0 {
			w.WriteHeader(f.deleteStatus)
			_, _ = io.WriteString(w, `{"errors": [{"code": "UNAUTHORIZED", "detail": "nope"}]}`)
			return
		}
		if !f.accepts(id, secret, hasBasic) || id != target {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
			return
		}
		f.deleted = append(f.deleted, target)
		delete(f.valid, target)
		_, _ = fmt.Fprintf(w, `{"client": {"id": %q}}`, target)

	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

// storedRecord reads the profile's templated-client file as JSON.
func storedRecord(t *testing.T, profile string) map[string]any {
	t.Helper()
	path, err := templatedClientPath(profile)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("templated client file: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("templated client file is not JSON: %v", err)
	}
	return doc
}

// storeLoginToken stores the default profile's token for svc in the login
// namespace: access token at and refresh token rt, granted the service's
// login scopes, expiring at expires.
func storeLoginToken(t *testing.T, svc Service, at, rt string, expires time.Time) {
	t.Helper()
	store, err := Store("")
	if err != nil {
		t.Fatal(err)
	}
	info := registry[svc]
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: info.resourceServer, Scope: info.scope,
		AccessToken: at, RefreshToken: rt, ExpiresAt: expires, TokenType: "Bearer"}); err != nil {
		t.Fatal(err)
	}
}

// issueToTemplatedClient creates the default profile's templated client
// and records it as the client the login token for each service was issued
// to, as a login through it would. It returns the client.
func issueToTemplatedClient(t *testing.T, services ...Service) Client {
	t.Helper()
	c, err := LoginClient(context.Background(), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var rss []string
	for _, svc := range services {
		rss = append(rss, registry[svc].resourceServer)
	}
	if err := recordIssuer("", LoginNamespace, c, rss); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTemplatedClientCreatedOnceThenReused(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()

	id, secret, err := TemplatedClient(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if id != "instance-1" || secret != "instance-secret-1" {
		t.Fatalf("TemplatedClient = %q, %q", id, secret)
	}
	id2, secret2, err := TemplatedClient(ctx, "", DefaultClientID)
	if err != nil {
		t.Fatal(err)
	}
	if id2 != id || secret2 != secret {
		t.Errorf("second call = %q, %q; want the stored %q", id2, secret2, id)
	}
	if len(f.templates) != 1 || f.templates[0] != DefaultClientID {
		t.Errorf("instances created from %v; want one from the default client", f.templates)
	}
	if f.createdWithAuth != 0 {
		t.Errorf("the create request must carry no Authorization header")
	}

	want := map[string]any{"client_id": id, "client_secret": secret, "template_id": DefaultClientID}
	if got := storedRecord(t, ""); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("stored %v, want %v", got, want)
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".globus-cli", "clients")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "default.json" {
		t.Errorf("clients dir holds %v; want only default.json (no temp files)", entries)
	}
}

func TestTemplatedClientFileModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file modes")
	}
	newFakeAuth(t)
	if _, _, err := TemplatedClient(context.Background(), "work", ""); err != nil {
		t.Fatal(err)
	}
	path, _ := templatedClientPath("work")
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s mode = %o, want %o", p, got, want)
		}
	}
}

// TestTemplatedClientIsNotAProfile checks that the templated client lives
// outside the tokens directory that Profiles (cli-profile-list) scans.
func TestTemplatedClientIsNotAProfile(t *testing.T) {
	newFakeAuth(t)
	if _, _, err := TemplatedClient(context.Background(), "work", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := Profiles(); err != nil || len(got) != 0 {
		t.Errorf("Profiles() = %v, %v; want none", got, err)
	}
}

func TestTemplatedClientRecreatedWhenTemplateChanges(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()
	idA, _, err := TemplatedClient(ctx, "", "template-a")
	if err != nil {
		t.Fatal(err)
	}
	idB, secretB, err := TemplatedClient(ctx, "", "template-b")
	if err != nil {
		t.Fatal(err)
	}
	if idA == idB {
		t.Errorf("a new template must give a new instance, got %q twice", idA)
	}
	if strings.Join(f.templates, ",") != "template-a,template-b" {
		t.Errorf("instances created from %v", f.templates)
	}
	got := storedRecord(t, "")
	if got["client_id"] != idB || got["client_secret"] != secretB || got["template_id"] != "template-b" {
		t.Errorf("stored %v; want the template-b instance", got)
	}
}

func TestTemplatedClientReplacesUnusableFile(t *testing.T) {
	f := newFakeAuth(t)
	path, _ := templatedClientPath("")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	if len(f.templates) != 1 || storedRecord(t, "")["client_id"] != "instance-1" {
		t.Errorf("an unreadable file should be replaced by a new instance")
	}
}

func TestIntrospectLoginWithSecretUsesConfiguredClient(t *testing.T) {
	f := newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	f.issuedTo["at-auth"] = "conf-id"
	res, err := IntrospectLogin(context.Background(), "", "conf-id", "conf-secret", ServiceAuth, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Active {
		t.Error("expected an active token")
	}
	if strings.Join(f.introspectedBy, ",") != "conf-id" {
		t.Errorf("introspected by %v; want conf-id", f.introspectedBy)
	}
	if len(f.templates) != 0 {
		t.Errorf("a configured secret must not create a templated client")
	}
	if path, _ := templatedClientPath(""); fileExists(path) {
		t.Error("a configured secret must not store a templated client")
	}
}

func TestIntrospectLoginUsesIssuingTemplatedClient(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	c := issueToTemplatedClient(t, ServiceAuth)
	f.issuedTo["at-auth"] = c.ID
	for range 2 {
		res, err := IntrospectLogin(ctx, "", "", "", ServiceAuth, &auth.IntrospectOptions{Include: "session_info"})
		if err != nil {
			t.Fatal(err)
		}
		if res.SessionInfo == nil || res.SessionInfo.SessionID != "sess-1" {
			t.Errorf("session info = %+v", res.SessionInfo)
		}
	}
	if len(f.templates) != 1 {
		t.Errorf("created %d instances; want 1", len(f.templates))
	}
	if strings.Join(f.introspectedBy, ",") != "instance-1,instance-1" {
		t.Errorf("introspected by %v", f.introspectedBy)
	}
	// The issuing client wins over a configured secret.
	if _, err := IntrospectLogin(ctx, "", "conf-id", "conf-secret", ServiceAuth, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.introspectedBy[len(f.introspectedBy)-1]; got != "instance-1" {
		t.Errorf("with a configured secret, introspected by %s; want the issuing instance-1", got)
	}
}

// TestIntrospectLoginLegacyProfile checks that a login made as the native
// client is a MissingLoginError telling the user to log in again, with no
// request to Auth, whether or not a templated client is stored.
func TestIntrospectLoginLegacyProfile(t *testing.T) {
	f := newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	f.issuedTo["at-auth"] = DefaultClientID
	check := func(when string) {
		t.Helper()
		_, err := IntrospectLogin(context.Background(), "", "", "", ServiceAuth, nil)
		var mle *errhooks.MissingLoginError
		if !errors.As(err, &mle) {
			t.Fatalf("%s: got %v; want a MissingLoginError", when, err)
		}
		for _, want := range []string{"native client", "Log in again to enable introspection", "Please run:\n\n  globus login\n"} {
			if !strings.Contains(mle.Message, want) {
				t.Errorf("%s: message %q lacks %q", when, mle.Message, want)
			}
		}
		if len(f.introspectedBy) != 0 || len(f.tokenRequests) != 0 {
			t.Errorf("%s: introspected %v, token requests %d; want no request", when, f.introspectedBy, len(f.tokenRequests))
		}
	}
	check("no templated client")
	if len(f.templates) != 0 {
		t.Errorf("a legacy profile must not create a templated client")
	}
	// A templated client the previous version created only to introspect.
	if _, _, err := TemplatedClient(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	check("unused templated client")
}

func TestIntrospectLoginInactiveTokenIsError(t *testing.T) {
	f := newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	issueToTemplatedClient(t, ServiceAuth)
	f.issuedTo["at-auth"] = "someone-else" // e.g. revoked, or another client's
	res, err := IntrospectLogin(context.Background(), "", "", "", ServiceAuth, nil)
	var mle *errhooks.MissingLoginError
	if !errors.As(err, &mle) || res != nil {
		t.Fatalf("got %+v, %v; want a MissingLoginError", res, err)
	}
	if !strings.Contains(mle.Message, "Globus Auth reports that your Globus Auth token is not active.") ||
		!strings.Contains(mle.Message, "globus login --force") {
		t.Errorf("message = %q", mle.Message)
	}
}

func TestIntrospectLoginRefreshesExpiredToken(t *testing.T) {
	f := newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-old", "rt-auth", time.Now().Add(-time.Minute))
	c := issueToTemplatedClient(t, ServiceAuth)
	f.issuedTo["rt-auth"] = c.ID
	if _, err := IntrospectLogin(context.Background(), "", "", "", ServiceAuth, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.tokenRequests) != 1 || f.tokenRequests[0].user != c.ID {
		t.Fatalf("token requests %+v; want one refresh as %s", f.tokenRequests, c.ID)
	}
	td, err := TokenFor("", ServiceAuth)
	if err != nil {
		t.Fatal(err)
	}
	if td.AccessToken != "at-1" || td.RefreshToken != "rt-auth" || td.IsExpired() {
		t.Errorf("stored %+v; want the refreshed access token, the same refresh token", td)
	}
}

func TestIntrospectLoginReplacesRejectedClient(t *testing.T) {
	f := newFakeAuth(t)
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	// A stored instance that Auth no longer knows (e.g. Globus deleted it),
	// which issued the token.
	if err := saveTemplatedClient("", &templatedClientRecord{ClientID: "stale", ClientSecret: "stale-secret", TemplateID: DefaultClientID,
		Issued: map[string][]string{LoginNamespace: {"auth.globus.org"}}}); err != nil {
		t.Fatal(err)
	}
	f.issuedTo["at-auth"] = "stale"
	_, err := IntrospectLogin(context.Background(), "", "", "", ServiceAuth, nil)
	if strings.Join(f.introspectedBy, ",") != "stale,instance-1" {
		t.Errorf("introspected by %v; want stale then instance-1", f.introspectedBy)
	}
	// The new instance cannot see the old one's token: that is an error,
	// not an empty result.
	var mle *errhooks.MissingLoginError
	if !errors.As(err, &mle) || !strings.Contains(mle.Message, "not active") {
		t.Errorf("got %v; want the inactive-token MissingLoginError", err)
	}
	if got := storedRecord(t, ""); got["client_id"] != "instance-1" || got["issued"] != nil {
		t.Errorf("stored %v; want the new instance, with no tokens issued to it", got)
	}
}

func TestIntrospectLoginRetriesOnlyOnce(t *testing.T) {
	f := newFakeAuth(t)
	f.rejectInstances = true
	storeLoginToken(t, ServiceAuth, "at-auth", "rt-auth", time.Now().Add(time.Hour))
	if err := saveTemplatedClient("", &templatedClientRecord{ClientID: "stale", ClientSecret: "stale-secret", TemplateID: DefaultClientID,
		Issued: map[string][]string{LoginNamespace: {"auth.globus.org"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := IntrospectLogin(context.Background(), "", "", "", ServiceAuth, nil); err == nil || !isClientRejected(err) {
		t.Fatalf("got %v; want the retry's 401", err)
	}
	if len(f.templates) != 1 || len(f.introspectedBy) != 2 {
		t.Errorf("created %d instances, introspected %d times; want 1 and 2", len(f.templates), len(f.introspectedBy))
	}
}

func TestDeleteTemplatedClient(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()
	if id, err := DeleteTemplatedClient(ctx, ""); id != "" || err != nil {
		t.Fatalf("nothing stored: DeleteTemplatedClient = %q, %v", id, err)
	}

	id, _, err := TemplatedClient(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	f.deleteStatus = http.StatusUnauthorized
	if got, err := DeleteTemplatedClient(ctx, ""); got != id || err == nil {
		t.Fatalf("rejected delete = %q, %v; want %q and an error", got, err, id)
	}
	if path, _ := templatedClientPath(""); !fileExists(path) {
		t.Error("a failed delete must keep the stored credential")
	}

	f.deleteStatus = 0
	if got, err := DeleteTemplatedClient(ctx, ""); got != id || err != nil {
		t.Fatalf("DeleteTemplatedClient = %q, %v", got, err)
	}
	if strings.Join(f.deleted, ",") != id {
		t.Errorf("deleted %v; want %s, authenticated as itself", f.deleted, id)
	}
	if path, _ := templatedClientPath(""); fileExists(path) {
		t.Error("a deleted client's credential must be removed")
	}
}

func TestTemplatedClientRejectsPathProfiles(t *testing.T) {
	newFakeAuth(t)
	for _, p := range []string{"../evil", `a\b`, ".."} {
		if _, _, err := TemplatedClient(context.Background(), p, ""); err == nil {
			t.Errorf("profile %q: expected an error", p)
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
