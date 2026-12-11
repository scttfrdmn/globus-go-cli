// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

func TestCollectionShowResolvesEndpointFromCollectionID(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, false)),
	})

	out, err := run(t, CollectionCmd(), "text", "show", testMappedID)
	if err != nil {
		t.Fatal(err)
	}
	if tr := only(t, m.transferReqs); tr.Path != "/v0.10/endpoint/"+testMappedID {
		t.Errorf("collection should be looked up in Transfer, got %s", tr.Path)
	}
	call := m.managerCalls[0]
	if call.EndpointID != testEndpointID || call.ManagerURL != m.gcsURL ||
		call.Scope != "urn:globus:auth:scope:"+testEndpointID+":manage_collections" || call.Namespace != globusauth.LoginNamespace {
		t.Errorf("manager client should target the owning endpoint's manage_collections scope, got %+v", call)
	}
	if req := only(t, m.gcsReqs); req.Method != http.MethodGet || len(req.Query) != 0 {
		t.Errorf("unexpected GCS request %+v", req)
	}
	// Python's standard_collection_fields, in order, without the fields the
	// document leaves out or sets to null (Mapped Collection ID, User
	// Credential ID, Contact Info, Collection Info Link, User Message Link).
	want := recordText(
		"Display Name", "Happy Fun Collection Name",
		"Owner", testUsername,
		"ID", testMappedID,
		"Collection Type", "mapped",
		"Storage Gateway ID", testGatewayID,
		"Connector", "POSIX",
		"Allow Guest Collections", "True",
		"Disable Anonymous Writes", "False",
		"High Assurance", "False",
		"Authentication Timeout (Minutes)", "15840",
		"Multi-factor Authentication", "False",
		"Manager URL", m.gcsURL,
		"HTTPS URL", "https://m-abc123.xyz.data.globus.org",
		"TLSFTP URL", "tlsftp://m-abc123.xyz.data.globus.org:443",
		"Force Encryption", "False",
		"Public", "True",
		"Organization", "Globus",
		"Department", "Testing",
		"Keywords", "happy,fun",
		"Description", "A collection for testing",
		"Contact E-mail", "support@globus.org",
		"User Message", "Welcome",
	)
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
}

// recordText renders key/value pairs the way printRecord does.
func recordText(kv ...string) string {
	width := 0
	for i := 0; i < len(kv); i += 2 {
		width = max(width, len(kv[i]))
	}
	var b strings.Builder
	for i := 0; i < len(kv); i += 2 {
		fmt.Fprintf(&b, "%-*s %s\n", width+1, kv[i]+":", kv[i+1])
	}
	return b.String()
}

func TestCollectionShowPrivatePolicies(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, false)),
	})
	out, err := run(t, CollectionCmd(), "text", "show", testMappedID, "--include-private-policies")
	if err != nil {
		t.Fatal(err)
	}
	if got := only(t, m.gcsReqs).Query.Get("include"); got != "private_policies" {
		t.Errorf("include = %q", got)
	}
	// PRIVATE_FIELDS follow the standard fields, in Python's order;
	// sharing_users_deny is absent from the document.
	wantTail := strings.Join([]string{
		"User Message:                     Welcome",
		"Root Path:                        /",
		"Default Directory:                /~/",
		`Sharing Path Restrictions:        {"DATA_TYPE": "path_restrictions#1.0.0", "read": ["/public"], "read_write": ["/home"]}`,
		"Sharing Allowed Users:            alice",
		"Sharing Allowed POSIX Groups:     globus",
		"Sharing Denied POSIX Groups:      ",
	}, "\n") + "\n"
	if !strings.HasSuffix(out, wantTail) {
		t.Errorf("output:\n%s\nshould end with:\n%s", out, wantTail)
	}
	if strings.Contains(out, "Sharing Denied Users:") {
		t.Errorf("absent sharing_users_deny should be hidden:\n%s", out)
	}
}

func TestCollectionShowLegacyEndpointFirst(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, false)),
	})
	out, err := run(t, CollectionCmd(), "json", "show", testEndpointID, testMappedID)
	if err != nil {
		t.Fatal(err)
	}
	if tr := only(t, m.transferReqs); tr.Path != "/v0.10/endpoint/"+testEndpointID {
		t.Errorf("legacy form should resolve the given endpoint, got %s", tr.Path)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if doc["id"] != testMappedID || doc["DATA_TYPE"] != "collection#1.12.0" {
		t.Errorf("-F json should emit the collection document, got %v", doc)
	}
}

func TestCollectionShowRejectsEndpointID(t *testing.T) {
	m := newMockServices(t)
	_, err := run(t, CollectionCmd(), "text", "show", testEndpointID)
	want := fmt.Sprintf("Expected %s to be a collection ID. Instead, found it was of type 'Globus Connect Server v5 Endpoint'.", testEndpointID)
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	if len(m.gcsReqs) != 0 || len(m.managerCalls) != 0 {
		t.Error("no GCS client should be built for the wrong entity type")
	}
}

func TestCollectionShowRejectsNonUUID(t *testing.T) {
	newMockServices(t)
	_, err := run(t, CollectionCmd(), "text", "show", "not-a-uuid")
	if err == nil || !strings.Contains(err.Error(), "is not a valid UUID") {
		t.Fatalf("got %v", err)
	}
}

func TestCollectionListPaginatesFiltersAndLimits(t *testing.T) {
	m := newMockServices(t)
	coll := func(n int) string {
		return fmt.Sprintf(`{"DATA_TYPE": "collection#1.0.0", "public": true, "id": "c%d", "display_name": "Collection %d",
		  "identity_id": %q, "collection_type": "mapped", "storage_gateway_id": %q, "high_assurance": false,
		  "authentication_timeout_mins": 15840}`, n, n, testIdentityID, testGatewayID)
	}
	m.gcs = func(r recorded) (int, string) {
		if r.Path != "/api/collections" {
			t.Errorf("unexpected path %s", r.Path)
		}
		if r.Query.Get("marker") == "" {
			return http.StatusOK, gcsPage(true, "m2", coll(1), coll(2))
		}
		return http.StatusOK, gcsPage(false, "", coll(3), coll(4))
	}

	out, err := run(t, CollectionCmd(), "json", "list", testEndpointID,
		"--filter", "mapped-collections", "--filter", "Managed_By_Me", "--limit", "3",
		"--mapped-collection-id", testMappedID, "--include-private-policies")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.gcsReqs) != 2 || m.gcsReqs[1].Query.Get("marker") != "m2" {
		t.Fatalf("expected two pages following the marker, got %+v", m.gcsReqs)
	}
	q := m.gcsReqs[0].Query
	if q.Get("filter") != "mapped_collections,managed_by_me" || q.Get("include") != "private_policies" ||
		q.Get("mapped_collection_id") != testMappedID {
		t.Errorf("unexpected query %v", q)
	}
	var doc struct {
		Data []map[string]interface{} `json:"DATA"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if len(doc.Data) != 3 || doc.Data[2]["id"] != "c3" {
		t.Errorf("--limit 3 should yield c1..c3 under DATA, got %v", doc.Data)
	}

	m.gcsReqs = nil
	out, err = run(t, CollectionCmd(), "text", "list", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "ID", "DisplayName", "Owner", "CollectionType", "StorageGatewayID",
		"Collection 4", testUsername, testGatewayID)
}

func TestCollectionListRejectsUnknownFilter(t *testing.T) {
	newMockServices(t)
	_, err := run(t, CollectionCmd(), "text", "list", testEndpointID, "--filter", "everything")
	if err == nil || !strings.Contains(err.Error(), "Invalid value for '--filter'") {
		t.Fatalf("got %v", err)
	}
}

func TestCollectionUpdateBuildsVersionedMappedDocument(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"PATCH /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, false)),
	})
	out, err := run(t, CollectionCmd(), "text", "update", testMappedID,
		"--display-name", "Renamed", "--user-message", "hi", "--verify", "force",
		"--sharing-user-allow", "bob", "--no-allow-guest-collections",
		"--sharing-restrict-paths", `{"DATA_TYPE": "path_restrictions#1.0.0", "read": ["/"]}`)
	if err != nil {
		t.Fatal(err)
	}
	body := only(t, m.gcsReqs).Body
	want := map[string]interface{}{
		"DATA_TYPE":               "collection#1.4.0",
		"collection_type":         "mapped",
		"display_name":            "Renamed",
		"user_message":            "hi",
		"force_verify":            true,
		"disable_verify":          false,
		"allow_guest_collections": false,
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%q] = %v, want %v", k, body[k], v)
		}
	}
	if _, ok := body["public"]; ok {
		t.Error("update must not send public unless --public/--private is given")
	}
	if fmt.Sprint(body["sharing_users_allow"]) != "[bob]" {
		t.Errorf("sharing_users_allow = %v", body["sharing_users_allow"])
	}
	if paths, _ := body["sharing_restrict_paths"].(map[string]interface{}); paths["DATA_TYPE"] != "path_restrictions#1.0.0" {
		t.Errorf("sharing_restrict_paths = %v", body["sharing_restrict_paths"])
	}
	if strings.TrimSpace(out) != "code: success" {
		t.Errorf("output = %q", out)
	}
}

func TestCollectionUpdatePrintsResponse(t *testing.T) {
	m := newMockServices(t)
	// A field the SDK's Collection does not model, to tell the document GCS
	// sent from a re-encoded one.
	updated := strings.Replace(mappedCollectionDoc(m.gcsURL, false), `"public": true,`, `"public": true, "acl_expiration_mins": 30,`, 1)
	m.gcs = routes(t, map[string]string{
		"PATCH /api/collections/" + testMappedID: strings.Replace(gcsResult(updated), `"code": "success"`, `"code": "updated"`, 1),
	})
	out, err := run(t, CollectionCmd(), "text", "update", testMappedID, "--description", "x")
	if err != nil {
		t.Fatal(err)
	}
	if out != "code: updated\n" {
		t.Errorf("text output should be the response's code, got %q", out)
	}
	out, err = run(t, CollectionCmd(), "json", "update", testMappedID, "--description", "x")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if doc["id"] != testMappedID || doc["acl_expiration_mins"] != float64(30) {
		t.Errorf("-F json should print the updated collection as GCS sent it, got %v", doc)
	}
}

func TestCollectionUpdateClearsOptions(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"PATCH /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, false)),
	})
	if _, err := run(t, CollectionCmd(), "text", "update", testMappedID,
		"--description", "", "--info-link", "", "--contact-info", "", "--contact-email", "",
		"--organization", "", "--department", "", "--default-directory", "",
		"--user-message", "", "--user-message-link", "",
		"--keywords", "", "--sharing-user-allow", "", "--sharing-user-deny", "",
		"--display-name", "", "--domain-name", "", "--sharing-restrict-paths", "null"); err != nil {
		t.Fatal(err)
	}
	body := only(t, m.gcsReqs).Body
	// StringOrNull options send null for "".
	for _, key := range []string{"description", "info_link", "contact_info", "contact_email", "organization",
		"department", "default_directory", "user_message", "user_message_link", "sharing_restrict_paths"} {
		if v, ok := body[key]; !ok || v != nil {
			t.Errorf("%s should be sent as null, got %v (present %t)", key, v, ok)
		}
	}
	// List options send [] for "".
	for _, key := range []string{"keywords", "sharing_users_allow", "sharing_users_deny"} {
		if v, ok := body[key].([]interface{}); !ok || len(v) != 0 {
			t.Errorf("%s should be sent as [], got %v", key, body[key])
		}
	}
	// Plain string options send "" as given.
	for _, key := range []string{"display_name", "domain_name"} {
		if v, ok := body[key]; !ok || v != "" {
			t.Errorf("%s should be sent as \"\", got %v (present %t)", key, v, ok)
		}
	}
	// Null and empty fields still count toward DATA_TYPE (sharing_users_*: 1.2.0).
	if body["DATA_TYPE"] != "collection#1.2.0" {
		t.Errorf("DATA_TYPE = %v", body["DATA_TYPE"])
	}
}

func TestCollectionUpdateRejectsMappedOptionsOnGuest(t *testing.T) {
	m := newMockServices(t)
	_, err := run(t, CollectionCmd(), "text", "update", testGuestID, "--domain-name", "x.example.org", "--sharing-user-deny", "eve")
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"Globus Connect Server v5 Guest Collection", "--domain-name", "--sharing-user-deny"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
	if len(m.gcsReqs) != 0 {
		t.Error("no PATCH should be sent")
	}
}

func TestCollectionUpdateGuestActivityNotifications(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"PATCH /api/collections/" + testGuestID: gcsResult(guestCollectionDoc(testGuestID, "Guest")),
	})
	if _, err := run(t, CollectionCmd(), "text", "update", testGuestID, "--activity-notifications", "failed"); err != nil {
		t.Fatal(err)
	}
	body := only(t, m.gcsReqs).Body
	if body["collection_type"] != "guest" || body["DATA_TYPE"] != "collection#1.14.0" {
		t.Errorf("unexpected body %v", body)
	}
	policy, _ := json.Marshal(body["activity_notification_policy"])
	if string(policy) != `{"status":["failed"],"transfer_use":["destination","source"]}` {
		t.Errorf("activity_notification_policy = %s", policy)
	}
}

func TestCollectionDelete(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"DELETE /api/collections/" + testGuestID: `{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [], "detail": "success", "has_next_page": false, "http_response_code": 200}`,
	})
	out, err := run(t, CollectionCmd(), "text", "delete", testGuestID)
	if err != nil {
		t.Fatal(err)
	}
	only(t, m.gcsReqs)
	if strings.TrimSpace(out) != "success" {
		t.Errorf("output = %q", out)
	}

	m.gcsReqs = nil
	out, err = run(t, CollectionCmd(), "json", "delete", testEndpointID, testGuestID)
	if err != nil {
		t.Fatal(err)
	}
	// -F json prints the response document, as the Python CLI does.
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if doc["code"] != "success" || doc["DATA_TYPE"] != "result#1.0.0" || doc["http_response_code"] != float64(200) {
		t.Errorf("-F json output = %v", doc)
	}

	// The text output is the code GCS returned.
	m.gcs = routes(t, map[string]string{
		"DELETE /api/collections/" + testGuestID: `{"DATA_TYPE": "result#1.0.0", "code": "accepted", "data": [], "http_response_code": 202}`,
	})
	if out, err = run(t, CollectionCmd(), "text", "delete", testGuestID); err != nil {
		t.Fatal(err)
	}
	if out != "accepted\n" {
		t.Errorf("output = %q", out)
	}
}

func TestCollectionCreateMappedSelectsOnlyGateway(t *testing.T) {
	m := newMockServices(t)
	created := mappedCollectionDoc(m.gcsURL, false)
	m.gcs = routes(t, map[string]string{
		"GET /api/storage_gateways": gcsResult(fixtureStorageGateway1),
		"POST /api/collections":     gcsResult(created),
	})
	out, err := run(t, CollectionCmd(), "text", "create", "mapped", testEndpointID, "Happy Fun Collection Name",
		"--description", "A collection for testing", "--posix-sharing-group-allow", "globus")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.gcsReqs) != 2 {
		t.Fatalf("expected storage gateway lookup then create, got %+v", m.gcsReqs)
	}
	body := m.gcsReqs[1].Body
	want := map[string]interface{}{
		"DATA_TYPE":            "collection#1.0.0",
		"collection_type":      "mapped",
		"display_name":         "Happy Fun Collection Name",
		"collection_base_path": "/",
		"storage_gateway_id":   "a0cbde58-0183-11ea-92bd-9cb6d0d9fd63",
		"identity_id":          testIdentityID,
		"public":               true,
		"description":          "A collection for testing",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%q] = %v, want %v", k, body[k], v)
		}
	}
	pol, _ := json.Marshal(body["policies"])
	if string(pol) != `{"DATA_TYPE":"posix_collection_policies#1.0.0","sharing_groups_allow":["globus"],"sharing_groups_deny":[]}` {
		t.Errorf("policies = %s", pol)
	}
	// The identity defaults to the current user; the created collection's
	// owner is then shown as a username.
	if len(m.authReqs) != 2 || m.authReqs[0].Path != "/oauth2/userinfo" || m.authReqs[1].Query.Get("ids") != testIdentityID {
		t.Errorf("expected userinfo then the owner's lookup, auth requests %+v", m.authReqs)
	}
	mustContain(t, out, "Display Name:", "Happy Fun Collection Name", "ID:", testMappedID, "Owner:", testUsername)
}

func TestCollectionCreateMappedNeedsGatewayChoice(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/storage_gateways": gcsResult(fixtureStorageGateway1, fixtureStorageGateway2),
	})
	_, err := run(t, CollectionCmd(), "text", "create", "mapped", testEndpointID, "Name")
	if err == nil || !strings.Contains(err.Error(), "multiple storage gateways") {
		t.Fatalf("got %v", err)
	}
}

func TestCollectionCreateGuestSelectsCredentialAndRequestsDataAccess(t *testing.T) {
	m := newMockServices(t)
	otherCred := strings.Replace(strings.Replace(fixtureUserCredential, testCredentialID, "c96b8f70-1448-46db-89af-292623c93ee4", 1),
		`"username": "testuser"`, `"username": "otheruser"`, 1)
	m.gcs = func(r recorded) (int, string) {
		switch r.Method + " " + r.Path {
		case "GET /api/collections/" + testMappedID:
			return http.StatusOK, gcsResult(mappedCollectionDoc(m.gcsURL, false))
		case "GET /api/user_credentials":
			return http.StatusOK, gcsResult(fixtureUserCredential, otherCred)
		case "POST /api/collections":
			return http.StatusOK, gcsResult(guestCollectionDoc(testGuestID, "My Guest"))
		}
		t.Errorf("unexpected GCS request %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{}`
	}
	out, err := run(t, CollectionCmd(), "text", "create", "guest", testMappedID, "/projects", "My Guest",
		"--local-username", "testuser", "--activity-notifications", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.gcsReqs) != 3 {
		t.Fatalf("expected 3 GCS requests, got %+v", m.gcsReqs)
	}
	if got := m.gcsReqs[1].Query.Get("storage_gateway"); got != testGatewayID {
		t.Errorf("credentials should be listed on the mapped collection's gateway, got %q", got)
	}
	post := m.gcsReqs[2]
	dataAccessNS := "globus-cli-gcs-data-access-" + testMappedID
	if post.Auth != "Bearer token-"+dataAccessNS {
		t.Errorf("create should use the data_access-dependent consent, got %q", post.Auth)
	}
	last := m.managerCalls[len(m.managerCalls)-1]
	wantScope := fmt.Sprintf("urn:globus:auth:scope:%s:manage_collections[https://auth.globus.org/scopes/%s/data_access]", testEndpointID, testMappedID)
	if last.Scope != wantScope || last.Namespace != dataAccessNS {
		t.Errorf("data access consent = %+v, want scope %s", last, wantScope)
	}
	body := post.Body
	want := map[string]interface{}{
		"DATA_TYPE":            "collection#1.14.0",
		"collection_type":      "guest",
		"mapped_collection_id": testMappedID,
		"collection_base_path": "/projects",
		"display_name":         "My Guest",
		"user_credential_id":   testCredentialID,
		"identity_id":          testIdentityID,
		"public":               true,
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%q] = %v, want %v", k, body[k], v)
		}
	}
	mustContain(t, out, "Display Name:", "My Guest", "Mapped Collection ID:", testMappedID, "User Credential ID:", testCredentialID)
}

func TestCollectionCreateGuestHighAssuranceSkipsDataAccess(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, true)),
		"POST /api/collections":                gcsResult(guestCollectionDoc(testGuestID, "HA Guest")),
	})
	if _, err := run(t, CollectionCmd(), "text", "create", "guest", testMappedID, "/", "HA Guest",
		"--user-credential-id", testCredentialID, "--identity-id", testIdentityID); err != nil {
		t.Fatal(err)
	}
	if len(m.managerCalls) != 1 || m.managerCalls[0].Namespace != globusauth.LoginNamespace {
		t.Errorf("a high-assurance mapped collection needs only manage_collections, got %+v", m.managerCalls)
	}
	if ar := only(t, m.authReqs); ar.Path != "/api/identities" || ar.Query.Get("ids") != testIdentityID {
		t.Errorf("--identity-id should avoid the userinfo lookup (only the owner is looked up), got %+v", m.authReqs)
	}

	// -F json prints the created collection as GCS sent it.
	out, err := run(t, CollectionCmd(), "json", "create", "guest", testMappedID, "/", "HA Guest",
		"--user-credential-id", testCredentialID, "--identity-id", testIdentityID)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if doc["id"] != testGuestID || doc["DATA_TYPE"] != "collection#1.12.0" || doc["collection_base_path"] != "/projects" {
		t.Errorf("-F json should print the created collection, got %v", doc)
	}
}

func TestCollectionCreateGuestNoCredential(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/collections/" + testMappedID: gcsResult(mappedCollectionDoc(m.gcsURL, false)),
		"GET /api/user_credentials":            gcsResult(),
	})
	_, err := run(t, CollectionCmd(), "text", "create", "guest", testMappedID, "/", "Guest")
	if err == nil || !strings.Contains(err.Error(), "No valid gcs user credentials discovered") ||
		!strings.Contains(err.Error(), "Endpoint ID: "+testEndpointID) {
		t.Fatalf("got %v", err)
	}
}

func TestCollectionCreateGuestRequiresMappedCollection(t *testing.T) {
	newMockServices(t)
	_, err := run(t, CollectionCmd(), "text", "create", "guest", testGuestID, "/", "Guest")
	want := "Instead, found it was of type 'Globus Connect Server v5 Guest Collection'."
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v", err)
	}
}

func TestCollectionCreateLegacyForm(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"POST /api/collections": gcsResult(mappedCollectionDoc(m.gcsURL, false)),
	})
	out, err := run(t, CollectionCmd(), "text", "create", testEndpointID,
		"--type", "mapped", "--display-name", "Happy Fun Collection Name", "--storage-gateway-id", testGatewayID)
	if err != nil {
		t.Fatal(err)
	}
	body := only(t, m.gcsReqs).Body
	if body["collection_type"] != "mapped" || body["storage_gateway_id"] != testGatewayID || body["DATA_TYPE"] != "collection#1.0.0" {
		t.Errorf("unexpected body %v", body)
	}
	if strings.TrimSpace(out) != fmt.Sprintf("Created collection %s (Happy Fun Collection Name)", testMappedID) {
		t.Errorf("legacy output = %q", out)
	}

	_, err = run(t, CollectionCmd(), "text", "create", testEndpointID, "--display-name", "x")
	if err == nil || !strings.Contains(err.Error(), `"type"`) {
		t.Errorf("legacy form without --type should fail, got %v", err)
	}
}

func TestCollectionRoleListShowDelete(t *testing.T) {
	m := newMockServices(t)
	coll := testMappedID
	m.gcs = routes(t, map[string]string{
		"GET /api/roles": gcsResult(
			roleDoc(testRoleID, "administrator", "urn:globus:auth:identity:"+testIdentityID, &coll),
			roleDoc("b2d3e4f5-6a7b-4c8d-9e0f-1a2b3c4d5e6f", "access_manager", "urn:globus:groups:id:fdb38a24-03c1-11e3-86f7-12313809f035", &coll)),
		"GET /api/roles/" + testRoleID:    gcsResult(roleDoc(testRoleID, "administrator", "urn:globus:auth:identity:"+testIdentityID, &coll)),
		"DELETE /api/roles/" + testRoleID: deletedRoleResult,
	})

	out, err := run(t, CollectionCmd(), "text", "role", "list", testMappedID, "--all-roles")
	if err != nil {
		t.Fatal(err)
	}
	q := only(t, m.gcsReqs).Query
	if q.Get("collection_id") != testMappedID || q.Get("include") != "all_roles" {
		t.Errorf("unexpected query %v", q)
	}
	mustContain(t, out, "ID:        "+testRoleID, "Role:      administrator", "Principal: "+testUsername,
		"\n\nID:", "access_manager", "Principal: Globus Group (fdb38a24-03c1-11e3-86f7-12313809f035)")

	m.gcsReqs = nil
	out, err = run(t, CollectionCmd(), "text", "role", "show", testMappedID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "Role:      administrator")

	m.gcsReqs = nil
	out, err = run(t, CollectionCmd(), "text", "role", "delete", testMappedID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	if req := only(t, m.gcsReqs); req.Method != http.MethodDelete {
		t.Errorf("unexpected request %+v", req)
	}
	// The Python CLI prints the code here (the message for an endpoint role).
	if out != "success\n" {
		t.Errorf("output = %q", out)
	}
	out, err = run(t, CollectionCmd(), "json", "role", "delete", testMappedID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["message"] != "Deleted role "+testRoleID {
		t.Errorf("-F json should print the response document: %v\n%s", err, out)
	}
}
