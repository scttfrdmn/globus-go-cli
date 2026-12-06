// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package globusauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// fakeAuth is a mock Globus Auth serving the calls the templated client
// makes: creating a native app instance, introspecting a token as a client,
// and a client deleting itself.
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
}

// newFakeAuth isolates HOME and points AuthBaseURL at a fresh fakeAuth that
// accepts the confidential client conf-id:conf-secret.
func newFakeAuth(t *testing.T) *fakeAuth {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	f := &fakeAuth{t: t, valid: map[string]string{"conf-id": "conf-secret"}}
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

	case r.Method == http.MethodPost && r.URL.Path == "/v2/oauth2/token/introspect":
		f.introspectedBy = append(f.introspectedBy, id)
		if !f.accepts(id, secret, hasBasic) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error": "invalid_client"}`)
			return
		}
		_, _ = io.WriteString(w, `{"active": true, "client_id": "`+DefaultClientID+`", "sub": "user-1",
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
func storedRecord(t *testing.T, profile string) map[string]string {
	t.Helper()
	path, err := templatedClientPath(profile)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("templated client file: %v", err)
	}
	var doc map[string]string
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("templated client file is not JSON: %v", err)
	}
	return doc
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

	want := map[string]string{"client_id": id, "client_secret": secret, "template_id": DefaultClientID}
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

func TestIntrospectTokenWithSecretUsesConfiguredClient(t *testing.T) {
	f := newFakeAuth(t)
	res, err := IntrospectToken(context.Background(), "", "conf-id", "conf-secret", "at-auth", nil)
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

func TestIntrospectTokenWithoutSecretUsesTemplatedClient(t *testing.T) {
	f := newFakeAuth(t)
	ctx := context.Background()
	for range 2 {
		res, err := IntrospectToken(ctx, "", "", "", "at-auth", &auth.IntrospectOptions{Include: "session_info"})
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
}

func TestIntrospectTokenReplacesRejectedClient(t *testing.T) {
	f := newFakeAuth(t)
	// A stored instance that Auth no longer knows (e.g. Globus deleted it).
	if err := saveTemplatedClient("", &templatedClientRecord{ClientID: "stale", ClientSecret: "stale-secret", TemplateID: DefaultClientID}); err != nil {
		t.Fatal(err)
	}
	res, err := IntrospectToken(context.Background(), "", "", "", "at-auth", nil)
	if err != nil {
		t.Fatalf("expected a retry with a new instance, got %v", err)
	}
	if !res.Active {
		t.Error("expected an active token")
	}
	if strings.Join(f.introspectedBy, ",") != "stale,instance-1" {
		t.Errorf("introspected by %v; want stale then instance-1", f.introspectedBy)
	}
	if got := storedRecord(t, ""); got["client_id"] != "instance-1" {
		t.Errorf("stored %v; want the new instance", got)
	}
}

func TestIntrospectTokenRetriesOnlyOnce(t *testing.T) {
	f := newFakeAuth(t)
	f.rejectInstances = true
	if err := saveTemplatedClient("", &templatedClientRecord{ClientID: "stale", ClientSecret: "stale-secret", TemplateID: DefaultClientID}); err != nil {
		t.Fatal(err)
	}
	if _, err := IntrospectToken(context.Background(), "", "", "", "at-auth", nil); err == nil {
		t.Fatal("expected the retry's 401 to be returned")
	}
	if len(f.templates) != 1 || len(f.introspectedBy) != 2 {
		t.Errorf("created %d instances, introspected %d times; want 1 and 2", len(f.templates), len(f.introspectedBy))
	}

	// A just-created instance that is rejected is not replaced again.
	f.introspectedBy, f.templates = nil, nil
	if err := RemoveTemplatedClient(""); err != nil {
		t.Fatal(err)
	}
	if _, err := IntrospectToken(context.Background(), "", "", "", "at-auth", nil); err == nil {
		t.Fatal("expected a 401")
	}
	if len(f.templates) != 1 || len(f.introspectedBy) != 1 {
		t.Errorf("created %d instances, introspected %d times; want 1 and 1", len(f.templates), len(f.introspectedBy))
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
