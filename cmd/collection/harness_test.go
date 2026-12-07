// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

// IDs used across the tests. The identity, gateway, connector and credential
// IDs are those of upstream globus-sdk-python's GCS testing fixtures.
const (
	testEndpointID   = "6f2e3e4a-3c51-4b1a-9f8b-1e2d3c4b5a69"
	testMappedID     = "1405823f-0597-4a16-b296-46d4f0ae4b15"
	testGuestID      = "8c2e7f6a-7d3e-4c1b-a5f2-3b9d0e1f2a4c"
	testIdentityID   = "948847d4-ffcc-4ae0-ba3a-a4c88d480159"
	testGatewayID    = "82247cc9-3208-4d71-bd7f-1b8798c95e6b"
	testCredentialID = "af43d884-64a1-4414-897a-680c32374439"
	testRoleID       = "a1c2e3f4-5b6d-4e7f-8a9b-0c1d2e3f4a5b"
	posixConnectorID = "145812c8-decc-41f1-83cf-bb2a85a2a70b"
)

// recorded is one request a mock server received.
type recorded struct {
	Method, Path string
	Query        url.Values
	Auth         string
	Body         map[string]interface{}
	RawBody      []byte
}

// managerCall records one newManagerClient invocation.
type managerCall struct{ ManagerURL, EndpointID, Scope, Namespace string }

// mockServices fakes Transfer (endpoint documents), the GCS Manager and Auth.
type mockServices struct {
	t      *testing.T
	gcsURL string

	// transferDocs maps an endpoint/collection ID to its Transfer document.
	transferDocs map[string]string
	// gcs answers GCS Manager requests (status, JSON body).
	gcs func(r recorded) (int, string)
	// auth answers Auth requests; defaults to authDefault.
	auth func(r recorded) (int, string)

	transferReqs []recorded
	gcsReqs      []recorded
	authReqs     []recorded
	managerCalls []managerCall
}

// capture records a request.
func capture(t *testing.T, r *http.Request) recorded {
	t.Helper()
	rec := recorded{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Auth: r.Header.Get("Authorization")}
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		rec.RawBody = raw
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &rec.Body); err != nil {
				t.Errorf("request body is not a JSON object: %s", raw)
			}
		}
	}
	return rec
}

// newMockServices starts the three mock servers and points the package's
// client factories at them for the duration of the test.
func newMockServices(t *testing.T) *mockServices {
	t.Helper()
	m := &mockServices{t: t, transferDocs: map[string]string{}}
	write := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}

	gcsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := capture(t, r)
		m.gcsReqs = append(m.gcsReqs, rec)
		if m.gcs == nil {
			t.Errorf("unexpected GCS request %s %s", rec.Method, rec.Path)
			write(w, http.StatusNotFound, `{"code":"not_found"}`)
			return
		}
		status, body := m.gcs(rec)
		write(w, status, body)
	}))
	t.Cleanup(gcsSrv.Close)
	m.gcsURL = gcsSrv.URL

	transferSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := capture(t, r)
		m.transferReqs = append(m.transferReqs, rec)
		id := strings.TrimPrefix(rec.Path, "/v0.10/endpoint/")
		if doc, ok := m.transferDocs[id]; ok && rec.Method == http.MethodGet {
			write(w, http.StatusOK, doc)
			return
		}
		write(w, http.StatusNotFound, `{"code":"EndpointNotFound","message":"No such endpoint"}`)
	}))
	t.Cleanup(transferSrv.Close)

	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := capture(t, r)
		m.authReqs = append(m.authReqs, rec)
		handler := m.auth
		if handler == nil {
			handler = authDefault
		}
		status, body := handler(rec)
		write(w, status, body)
	}))
	t.Cleanup(authSrv.Close)

	origT, origM, origA := getTransferClient, newManagerClient, getAuthClient
	getTransferClient = func(ctx context.Context) (*transfer.Client, error) {
		return transfer.NewClient(ctx, &core.Config{BaseURL: transferSrv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	newManagerClient = func(ctx context.Context, managerURL, endpointID, dataAccessCollectionID string) (*gcs.CollectionClient, error) {
		// The scope and namespace globusauth.GCSConfig reads the token with.
		var deps []string
		if dataAccessCollectionID != "" {
			deps = []string{dataAccessCollectionID}
		}
		scope := globusauth.GCSManageCollectionsScope(endpointID, deps...)
		namespace := globusauth.GCSNamespace(dataAccessCollectionID)
		m.managerCalls = append(m.managerCalls, managerCall{managerURL, endpointID, scope, namespace})
		// The token names the namespace so tests can tell which consent
		// authorized each GCS request.
		return gcs.NewCollectionClient(ctx, managerURL, endpointID,
			&core.Config{AccessToken: "token-" + namespace, Scopes: []string{"test"}})
	}
	getAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: authSrv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getTransferClient, newManagerClient, getAuthClient = origT, origM, origA })

	m.transferDocs[testEndpointID] = endpointTransferDoc(testEndpointID, m.gcsURL)
	m.transferDocs[testMappedID] = mappedTransferDoc(testMappedID, testEndpointID, m.gcsURL)
	m.transferDocs[testGuestID] = guestTransferDoc(testGuestID, testMappedID, testEndpointID, m.gcsURL)
	return m
}

// testUsername is the username of the fixture identity testIdentityID.
const testUsername = "user@globus.org"

// fixtureIdentity is the Auth identity document of testIdentityID.
var fixtureIdentity = fmt.Sprintf(`{"id": %q, "username": %q, "status": "used", "identity_provider": "41143743-f3c8-4d60-bbdb-eeecaba85bd9", "name": "Test User", "email": "user@globus.org", "organization": "Globus"}`, testIdentityID, testUsername)

// authDefault answers userinfo with the fixture identity, and resolves the
// username "user@globus.org" and the ID testIdentityID to it.
func authDefault(r recorded) (int, string) {
	switch r.Path {
	case "/oauth2/userinfo":
		return http.StatusOK, fmt.Sprintf(`{"sub": %q, "preferred_username": %q, "name": "Test User", "email": "user@globus.org"}`, testIdentityID, testUsername)
	case "/api/identities":
		if r.Query.Get("usernames") == testUsername {
			return http.StatusOK, `{"identities": [` + fixtureIdentity + `]}`
		}
		return identitiesByID(map[string]string{testIdentityID: fixtureIdentity})(r)
	}
	return http.StatusNotFound, `{}`
}

// identitiesByID returns an Auth handler that answers GET /api/identities?ids=
// with the documents of the requested IDs it knows, as Auth does (unknown IDs
// are left out).
func identitiesByID(known map[string]string) func(recorded) (int, string) {
	return func(r recorded) (int, string) {
		if r.Path != "/api/identities" {
			return http.StatusNotFound, `{}`
		}
		var docs []string
		for _, id := range strings.Split(r.Query.Get("ids"), ",") {
			if doc, ok := known[id]; ok {
				docs = append(docs, doc)
			}
		}
		return http.StatusOK, `{"identities": [` + strings.Join(docs, ", ") + `]}`
	}
}

// routes builds a GCS handler from "METHOD /path" keys.
func routes(t *testing.T, table map[string]string) func(recorded) (int, string) {
	return func(r recorded) (int, string) {
		if body, ok := table[r.Method+" "+r.Path]; ok {
			return http.StatusOK, body
		}
		t.Errorf("unexpected GCS request %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{"code":"not_found"}`
	}
}

// gcsResult wraps data objects in the GCS result#1.0.0 envelope.
func gcsResult(objs ...string) string {
	return gcsPage(false, "", objs...)
}

// gcsPage is a result#1.0.0 page with marker pagination.
func gcsPage(hasNext bool, marker string, objs ...string) string {
	m := ""
	if marker != "" {
		m = fmt.Sprintf(`, "marker": %q`, marker)
	}
	return fmt.Sprintf(`{"DATA_TYPE": "result#1.0.0", "code": "success", "detail": "success", "http_response_code": 200, "has_next_page": %t%s, "data": [%s]}`,
		hasNext, m, strings.Join(objs, ", "))
}

// Transfer documents for GCSv5 entities (Transfer API endpoint documents).
func endpointTransferDoc(id, managerURL string) string {
	return fmt.Sprintf(`{"DATA_TYPE": "endpoint", "id": %q, "display_name": "Happy Fun Endpoint",
	  "entity_type": "GCSv5_endpoint", "owner_id": %q, "owner_string": "%s@clients.auth.globus.org",
	  "gcs_version": "5.4.80", "gcs_manager_url": %q, "non_functional": true,
	  "non_functional_endpoint_id": null, "non_functional_endpoint_display_name": null,
	  "mapped_collection_id": null, "host_endpoint_id": null, "high_assurance": false,
	  "public": true, "subscription_id": null, "DATA": []}`, id, id, id, managerURL)
}

func mappedTransferDoc(id, endpointID, managerURL string) string {
	return fmt.Sprintf(`{"DATA_TYPE": "endpoint", "id": %q, "display_name": "Happy Fun Collection Name",
	  "entity_type": "GCSv5_mapped_collection", "owner_id": %q, "gcs_version": "5.4.80",
	  "gcs_manager_url": %q, "non_functional": false, "non_functional_endpoint_id": %q,
	  "non_functional_endpoint_display_name": "Happy Fun Endpoint", "mapped_collection_id": null,
	  "host_endpoint_id": null, "high_assurance": false,
	  "https_server": "https://m-abc123.xyz.data.globus.org", "tlsftp_server": "tlsftp://m-abc123.xyz.data.globus.org:443",
	  "public": true, "DATA": []}`, id, endpointID, managerURL, endpointID)
}

func guestTransferDoc(id, mappedID, endpointID, managerURL string) string {
	return fmt.Sprintf(`{"DATA_TYPE": "endpoint", "id": %q, "display_name": "Happy Fun Guest Collection",
	  "entity_type": "GCSv5_guest_collection", "owner_id": %q, "gcs_version": "5.4.80",
	  "gcs_manager_url": %q, "non_functional": false, "non_functional_endpoint_id": %q,
	  "non_functional_endpoint_display_name": "Happy Fun Endpoint", "mapped_collection_id": %q,
	  "mapped_collection_display_name": "Happy Fun Collection Name", "host_endpoint_id": null,
	  "high_assurance": false, "public": true, "DATA": []}`, id, endpointID, managerURL, endpointID, mappedID)
}

// mappedCollectionDoc is a GCS collection document for the mapped collection.
func mappedCollectionDoc(managerURL string, highAssurance bool) string {
	return fmt.Sprintf(`{"DATA_TYPE": "collection#1.12.0", "id": %q, "display_name": "Happy Fun Collection Name",
	  "identity_id": %q, "collection_type": "mapped", "storage_gateway_id": %q, "connector_id": %q,
	  "collection_base_path": "/", "allow_guest_collections": true, "disable_anonymous_writes": false,
	  "high_assurance": %t, "require_mfa": false, "authentication_timeout_mins": 15840,
	  "manager_url": %q, "https_url": "https://m-abc123.xyz.data.globus.org",
	  "tlsftp_url": "tlsftp://m-abc123.xyz.data.globus.org:443", "force_encryption": false, "public": true,
	  "organization": "Globus", "department": "Testing", "keywords": ["happy", "fun"],
	  "description": "A collection for testing", "contact_email": "support@globus.org",
	  "contact_info": null, "info_link": null, "user_message": "Welcome", "user_message_link": null,
	  "domain_name": "m-abc123.xyz.data.globus.org", "root_path": "/", "default_directory": "/~/",
	  "sharing_restrict_paths": {"read_write": ["/home"], "DATA_TYPE": "path_restrictions#1.0.0", "read": ["/public"]},
	  "sharing_users_allow": ["alice"],
	  "policies": {"DATA_TYPE": "posix_collection_policies#1.0.0", "sharing_groups_allow": ["globus"], "sharing_groups_deny": []}}`,
		testMappedID, testIdentityID, testGatewayID, posixConnectorID, highAssurance, managerURL)
}

// guestCollectionDoc is a GCS collection document for a guest collection.
func guestCollectionDoc(id, displayName string) string {
	return fmt.Sprintf(`{"DATA_TYPE": "collection#1.12.0", "id": %q, "display_name": %q,
	  "identity_id": %q, "collection_type": "guest", "mapped_collection_id": %q,
	  "user_credential_id": %q, "storage_gateway_id": %q, "connector_id": %q,
	  "collection_base_path": "/projects", "high_assurance": false, "public": true,
	  "force_encryption": false, "https_url": "https://g-def456.xyz.data.globus.org"}`,
		id, displayName, testIdentityID, testMappedID, testCredentialID, testGatewayID, posixConnectorID)
}

// roleDoc is a GCS role document.
func roleDoc(id, role, principal string, collection *string) string {
	c := "null"
	if collection != nil {
		c = fmt.Sprintf("%q", *collection)
	}
	return fmt.Sprintf(`{"DATA_TYPE": "role#1.0.0", "id": %q, "collection": %s, "principal": %q, "role": %q}`, id, c, principal, role)
}

// deletedRoleResult answers DELETE /roles/{testRoleID}. Upstream has no
// fixture for it; it has the shape of the delete_user_credential one.
const deletedRoleResult = `{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [], "detail": "success",
  "has_next_page": false, "http_response_code": 200, "message": "Deleted role ` + testRoleID + `"}`

// Upstream globus-sdk-python GCS fixtures (testing/data/globus_connect_server).
const (
	fixtureUserCredential = `{"DATA_TYPE": "user_credential#1.0.0",
	  "connector_id": "145812c8-decc-41f1-83cf-bb2a85a2a70b", "display_name": "posix_credential",
	  "id": "af43d884-64a1-4414-897a-680c32374439", "identity_id": "948847d4-ffcc-4ae0-ba3a-a4c88d480159",
	  "invalid": false, "policies": {"DATA_TYPE": "posix_user_credential_policies#1.0.0"},
	  "provisioned": false, "storage_gateway_id": "82247cc9-3208-4d71-bd7f-1b8798c95e6b", "username": "testuser"}`
	fixtureS3UserCredential = `{"DATA_TYPE": "user_credential#1.0.0",
	  "connector_id": "7643e831-5f6c-4b47-a07f-8ee90f401d23", "display_name": "s3_credential",
	  "id": "c96b8f70-1448-46db-89af-292623c93ee4", "identity_id": "948847d4-ffcc-4ae0-ba3a-a4c88d480159",
	  "invalid": false, "policies": {"DATA_TYPE": "s3_user_credential_policies#1.0.0", "s3_key_id": "key_id", "s3_secret_key": "key_secret"},
	  "provisioned": true, "storage_gateway_id": "99aab7ac-8fde-40e2-b6db-44de8e59597a", "username": "testuser"}`
	fixtureCreatedUserCredential = `{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [{"DATA_TYPE": "user_credential#1.0.0",
	  "connector_id": "145812c8-decc-41f1-83cf-bb2a85a2a70b", "display_name": "updated_posix_credential",
	  "id": "af43d884-64a1-4414-897a-680c32374439", "identity_id": "948847d4-ffcc-4ae0-ba3a-a4c88d480159",
	  "invalid": false, "policies": {"DATA_TYPE": "posix_user_credential_policies#1.0.0"}, "provisioned": false,
	  "storage_gateway_id": "82247cc9-3208-4d71-bd7f-1b8798c95e6b", "username": "testuser"}],
	  "detail": "created", "has_next_page": false, "http_response_code": 201,
	  "message": "Created User Credential af43d884-64a1-4414-897a-680c32374439"}`
	fixtureDeletedUserCredential = `{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [], "detail": "success",
	  "has_next_page": false, "http_response_code": 200,
	  "message": "Deleted User Credential af43d884-64a1-4414-897a-680c32374439"}`
	fixtureStorageGateway1 = `{"DATA_TYPE": "storage_gateway#1.0.0", "id": "a0cbde58-0183-11ea-92bd-9cb6d0d9fd63",
	  "display_name": "example gateway 1", "connector_id": "145812c8-decc-41f1-83cf-bb2a85a2a70b",
	  "high_assurance": false, "authentication_assurance_timeout": 15840, "authentication_timeout_mins": 15840,
	  "allowed_domains": ["example.edu"], "mapping": "username_without_domain", "require_high_assurance": false,
	  "restrict_paths": {"DATA_TYPE": "path_restrictions#1.0.0", "read": ["/"]},
	  "policies": {"DATA_TYPE": "posix_storage_gateway#1.0.0", "groups_allow": ["globus"], "groups_deny": ["nonglobus"]},
	  "users_allow": ["user1"], "users_deny": ["user2"]}`
	fixtureStorageGateway2 = `{"DATA_TYPE": "storage_gateway#1.0.0", "id": "6840c8ba-eb98-11e9-b89c-9cb6d0d9fd63",
	  "display_name": "example gateway 2", "connector_id": "145812c8-decc-41f1-83cf-bb2a85a2a70b",
	  "high_assurance": false, "authentication_assurance_timeout": 15840, "authentication_timeout_mins": 15840,
	  "allowed_domains": ["example.edu", "a.example.org"], "mapping": "username_without_domain", "require_high_assurance": false,
	  "policies": {"DATA_TYPE": "posix_storage_gateway#1.0.0", "groups_allow": [], "groups_deny": []},
	  "users_allow": [], "users_deny": []}`
)

// gcsEndpointDoc is upstream's get_endpoint fixture (endpoint#1.2.0).
func gcsEndpointDoc(managerURL string) string {
	return fmt.Sprintf(`{"DATA_TYPE": "endpoint#1.2.0", "allow_udt": false, "contact_email": "user@globus.org",
	  "display_name": "Happy Fun Endpoint", "gcs_manager_url": %q, "gridftp_control_channel_port": 443,
	  "id": %q, "network_use": "normal", "organization": "Globus", "public": true, "subscription_id": null}`,
		managerURL, testEndpointID)
}

// gcsUpdateEndpointResult is upstream's update_endpoint fixture: its
// include_endpoint variant when includeEndpoint is set, and otherwise its
// default (no data, only the message).
func gcsUpdateEndpointResult(managerURL string, includeEndpoint bool) string {
	data := ""
	if includeEndpoint {
		data = gcsEndpointDoc(managerURL)
	}
	return fmt.Sprintf(`{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [%s], "detail": "success",
	  "has_next_page": false, "http_response_code": 200, "message": "Updated endpoint %s"}`, data, testEndpointID)
}

// run executes cmd with args in the given output format and returns stdout.
func run(t *testing.T, cmd *cobra.Command, format string, args ...string) (string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// mustContain fails the test for each want missing from out.
func mustContain(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// only returns the single recorded request, failing otherwise.
func only(t *testing.T, reqs []recorded) recorded {
	t.Helper()
	if len(reqs) != 1 {
		t.Fatalf("expected exactly one request, got %d: %+v", len(reqs), reqs)
	}
	return reqs[0]
}
