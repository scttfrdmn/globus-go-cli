// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// testGroupID is a Globus group ID used in principal URNs.
const testGroupID = "fdb38a24-03c1-11e3-86f7-12313809f035"

// identityNamesFor returns the identity renderer for output in format.
func identityNamesFor(t *testing.T, format string) *identityNames {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	return newIdentityNames(context.Background(), &cobra.Command{})
}

// identityDoc is an Auth identity document.
func identityDoc(id, username string) string {
	return fmt.Sprintf(`{"id": %q, "username": %q, "status": "used"}`, id, username)
}

func TestIdentityNamesBatchesLookups(t *testing.T) {
	m := newMockServices(t)
	known := map[string]string{}
	var ids []string
	for i := 0; i < 150; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		ids = append(ids, id)
		if i != 7 {
			known[id] = identityDoc(id, fmt.Sprintf("user%d@globus.org", i))
		}
	}
	m.auth = identitiesByID(known)

	names := identityNamesFor(t, "text")
	names.add(ids...)
	names.add(ids[:10]...) // duplicates are queued once
	if len(m.authReqs) != 0 {
		t.Fatalf("adding IDs must not look them up, got %d requests", len(m.authReqs))
	}

	for i, id := range ids {
		want := fmt.Sprintf("user%d@globus.org", i)
		if i == 7 {
			want = id // not known to Auth: shown as is
		}
		if got := names.username(id); got != want {
			t.Errorf("username(%s) = %q, want %q", id, got, want)
		}
	}
	// Asking again uses what was looked up.
	names.username(ids[0])
	names.username(ids[7])
	if err := names.Err(); err != nil {
		t.Fatal(err)
	}

	if len(m.authReqs) != 2 {
		t.Fatalf("expected 2 batched lookups, got %d", len(m.authReqs))
	}
	first := strings.Split(m.authReqs[0].Query.Get("ids"), ",")
	second := strings.Split(m.authReqs[1].Query.Get("ids"), ",")
	if len(first) != 100 || len(second) != 50 {
		t.Errorf("batch sizes = %d, %d; want 100, 50", len(first), len(second))
	}
	if first[0] != ids[0] || second[0] != ids[100] {
		t.Errorf("each batch should start with the ID asked for, got %s and %s", first[0], second[0])
	}
}

func TestIdentityNamesLooksUpUnqueuedID(t *testing.T) {
	m := newMockServices(t)
	names := identityNamesFor(t, "text")
	if got := names.username(testIdentityID); got != testUsername {
		t.Errorf("username = %q, want %q", got, testUsername)
	}
	if ar := only(t, m.authReqs); ar.Path != "/api/identities" || ar.Query.Get("ids") != testIdentityID {
		t.Errorf("unexpected lookup %+v", ar)
	}
}

func TestIdentityNamesPrincipals(t *testing.T) {
	m := newMockServices(t)
	unknown := "c699d42e-d274-11e5-bf75-1fc5bf53bb24"
	names := identityNamesFor(t, "text")
	names.addPrincipals("urn:globus:auth:identity:"+testIdentityID, "urn:globus:auth:identity:"+unknown,
		"urn:globus:groups:id:"+testGroupID, "None")

	for in, want := range map[string]string{
		"urn:globus:auth:identity:" + testIdentityID: testUsername,
		// An identity Auth does not know is shown by its ID, without the
		// URN prefix, as Python's render_identity_id falls back to.
		"urn:globus:auth:identity:" + unknown:         unknown,
		"urn:globus:auth:identity:not-a-uuid":         "not-a-uuid",
		"urn:globus:groups:id:" + testGroupID:         "Globus Group (" + testGroupID + ")",
		"urn:globus:auth:client:" + testIdentityID:    "urn:globus:auth:client:" + testIdentityID,
		"None":                                        "None",
		"":                                            "",
	} {
		if got := names.principal(in); got != want {
			t.Errorf("principal(%q) = %q, want %q", in, got, want)
		}
	}
	// The batch starts with whichever ID was asked for first.
	if ids := only(t, m.authReqs).Query.Get("ids"); ids != testIdentityID+","+unknown && ids != unknown+","+testIdentityID {
		t.Errorf("expected one lookup of both identities, got ids=%s", ids)
	}
}

func TestIdentityNamesOnlyForTextOutput(t *testing.T) {
	m := newMockServices(t)
	for _, format := range []string{"json", "unix", "csv"} {
		names := identityNamesFor(t, format)
		names.add(testIdentityID)
		if got := names.username(testIdentityID); got != testIdentityID {
			t.Errorf("%s: username = %q, want the ID", format, got)
		}
		if got := names.principal("urn:globus:auth:identity:" + testIdentityID); got != testIdentityID {
			t.Errorf("%s: principal = %q, want the ID", format, got)
		}
	}
	if len(m.authReqs) != 0 {
		t.Errorf("no Auth lookups expected, got %+v", m.authReqs)
	}
}

func TestCollectionListLooksUpOwnersOnce(t *testing.T) {
	m := newMockServices(t)
	other := "c699d42e-d274-11e5-bf75-1fc5bf53bb24"
	collection := func(id, owner string) string {
		return fmt.Sprintf(`{"DATA_TYPE": "collection#1.12.0", "id": %q, "display_name": "C %s",
		  "identity_id": %q, "collection_type": "mapped", "storage_gateway_id": %q}`, id, id, owner, testGatewayID)
	}
	m.gcs = routes(t, map[string]string{
		"GET /api/collections": gcsResult(collection("c1", testIdentityID), collection("c2", other), collection("c3", testIdentityID)),
	})
	m.auth = identitiesByID(map[string]string{
		testIdentityID: fixtureIdentity,
		other:          identityDoc(other, "other@globus.org"),
	})
	out, err := run(t, CollectionCmd(), "text", "list", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "C c1        | "+testUsername, "C c2        | other@globus.org", "C c3        | "+testUsername)
	if ar := only(t, m.authReqs); ar.Query.Get("ids") != testIdentityID+","+other {
		t.Errorf("expected one lookup of the distinct owners, got %+v", ar)
	}
}

func TestGCSRoleShowUsernames(t *testing.T) {
	m := newMockServices(t)
	coll := testMappedID
	m.gcs = routes(t, map[string]string{
		"GET /api/roles/" + testRoleID: gcsResult(roleDoc(testRoleID, "administrator", "urn:globus:auth:identity:"+testIdentityID, &coll)),
	})
	want := "ID:        " + testRoleID + "\nRole:      administrator\nPrincipal: " + testUsername + "\n"
	out, err := run(t, CollectionCmd(), "text", "role", "show", testMappedID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	if out != want {
		t.Errorf("collection role show:\n got  %q\n want %q", out, want)
	}
	out, err = run(t, GCSCmd(), "text", "endpoint", "role", "show", testEndpointID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	if out != want {
		t.Errorf("gcs endpoint role show:\n got  %q\n want %q", out, want)
	}
	if len(m.authReqs) != 2 {
		t.Errorf("expected one lookup per command, got %+v", m.authReqs)
	}
}

func TestIdentitiesStayRawInJSON(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/collections/" + testMappedID:          gcsResult(mappedCollectionDoc(m.gcsURL, false)),
		"GET /api/user_credentials/" + testCredentialID: gcsResult(fixtureUserCredential),
	})
	out, err := run(t, CollectionCmd(), "json", "show", testMappedID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, `"identity_id": "`+testIdentityID+`"`)
	out, err = run(t, UserCredentialCmd(), "json", "show", testEndpointID, testCredentialID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, `"identity_id": "`+testIdentityID+`"`)
	if strings.Contains(out, testUsername) {
		t.Errorf("-F json should print the document as returned:\n%s", out)
	}
	if len(m.authReqs) != 0 {
		t.Errorf("-F json should not look up identities, got %+v", m.authReqs)
	}
}

func TestIdentityLookupErrorFailsCommand(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/user_credentials/" + testCredentialID: gcsResult(fixtureUserCredential),
	})
	// globus-sdk-python's get_identities "unauthorized" fixture.
	m.auth = func(recorded) (int, string) {
		return http.StatusUnauthorized, `{"errors": [{"status": "401", "id": "foo", "code": "UNAUTHORIZED",
		  "title": "Unauthorized", "detail": "Call must be authenticated"}],
		  "error": "unauthorized", "error_description": "Unauthorized"}`
	}
	out, err := run(t, UserCredentialCmd(), "text", "show", testEndpointID, testCredentialID)
	if err == nil || !strings.HasPrefix(err.Error(), "failed to look up identities: ") {
		t.Errorf("expected the Auth error, got %v", err)
	}
	if strings.Contains(out, "Globus Identity") {
		t.Errorf("the record should not be printed, got %q", out)
	}
}
