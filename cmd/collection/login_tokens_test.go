// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package collection

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/tokenstorage"
)

// useStoredGCSTokens makes the GCS Manager clients the production ones,
// authorized from the token store of a temporary HOME.
func useStoredGCSTokens(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	t.Setenv("GLOBUS_CLIENT_ID", "")
	t.Setenv("GLOBUS_CLIENT_SECRET", "")
	viper.Set("profile", "")
	orig := newManagerClient
	newManagerClient = defaultManagerClient
	t.Cleanup(func() { newManagerClient = orig })
}

// storeGCSToken stores testEndpointID's manage_collections token in
// namespace, with access token at, as `globus login --gcs` stores it.
func storeGCSToken(t *testing.T, namespace, at string) {
	t.Helper()
	store, err := globusauth.NamespaceStore("", namespace)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Store(&tokenstorage.TokenData{ResourceServer: testEndpointID,
		Scope: "urn:globus:auth:scope:" + testEndpointID + ":manage_collections", AccessToken: at,
		RefreshToken: "rt-" + at, ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer"}); err != nil {
		t.Fatal(err)
	}
}

// assertMissingLogin fails unless err is a MissingLoginError with message.
func assertMissingLogin(t *testing.T, err error, message string) {
	t.Helper()
	var missing *errhooks.MissingLoginError
	if !errors.As(err, &missing) || missing.Message != message {
		t.Errorf("got %v; want MissingLoginError %q", err, message)
	}
}

// TestGCSCommandWithoutConsentIsMissingLogin checks that, as Python's
// get_gcs_client, a command without the endpoint's manage_collections
// consent fails with the `globus login --gcs` command to run, and does not
// ask for consent itself.
func TestGCSCommandWithoutConsentIsMissingLogin(t *testing.T) {
	m := newMockServices(t)
	useStoredGCSTokens(t)
	_, err := run(t, CollectionCmd(), "text", "show", testMappedID)
	assertMissingLogin(t, err, "Missing 'manage_collections' consent on an endpoint.\nPlease run:\n\n  globus login --gcs "+testEndpointID+"\n")
	if len(m.gcsReqs) != 0 {
		t.Errorf("GCS requests %+v; want none", m.gcsReqs)
	}
}

// TestCollectionCreateGuestUsesLoginGCSTokens checks that collection create
// guest reads the tokens `login --gcs ENDPOINT_ID:MAPPED_COLLECTION_ID`
// stores: the endpoint's manage_collections token in the login namespace,
// and its data_access one in the mapped collection's.
func TestCollectionCreateGuestUsesLoginGCSTokens(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) {
		switch r.Method + " " + r.Path {
		case "GET /api/collections/" + testMappedID:
			return http.StatusOK, gcsResult(mappedCollectionDoc(m.gcsURL, false))
		case "POST /api/collections":
			return http.StatusOK, gcsResult(guestCollectionDoc(testGuestID, "My Guest"))
		}
		t.Errorf("unexpected GCS request %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{}`
	}
	useStoredGCSTokens(t)
	storeGCSToken(t, globusauth.LoginNamespace, "at-manage")
	args := []string{"create", "guest", testMappedID, "/", "My Guest", "--user-credential-id", testCredentialID, "--identity-id", testIdentityID}

	_, err := run(t, CollectionCmd(), "text", args...)
	assertMissingLogin(t, err, "Missing 'data_access' consent on a mapped collection.\nPlease run:\n\n  globus login --gcs "+
		testEndpointID+":"+testMappedID+"\n")

	storeGCSToken(t, globusauth.GCSNamespace(testMappedID), "at-data-access")
	m.gcsReqs = nil
	if _, err := run(t, CollectionCmd(), "text", args...); err != nil {
		t.Fatal(err)
	}
	if len(m.gcsReqs) != 2 || m.gcsReqs[0].Auth != "Bearer at-manage" || m.gcsReqs[1].Auth != "Bearer at-data-access" {
		t.Errorf("GCS requests %+v; want the mapped collection read with the manage_collections token, "+
			"and the guest created with the data_access one", m.gcsReqs)
	}
}
