// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

func TestUserCredentialList(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/user_credentials": gcsResult(fixtureUserCredential, fixtureS3UserCredential),
	})
	out, err := run(t, UserCredentialCmd(), "text", "list", testEndpointID, "--storage-gateway", testGatewayID)
	if err != nil {
		t.Fatal(err)
	}
	if got := only(t, m.gcsReqs).Query.Get("storage_gateway"); got != testGatewayID {
		t.Errorf("storage_gateway = %q", got)
	}
	mustContain(t, out, "ID", "DisplayName", "GlobusIdentity", "LocalUsername", "Invalid",
		testCredentialID, "posix_credential", "s3_credential", testUsername, "testuser", "False")
	// Both credentials name the same identity: one Auth lookup.
	if ar := only(t, m.authReqs); ar.Query.Get("ids") != testIdentityID {
		t.Errorf("identity lookup = %+v", ar)
	}

	out, err = run(t, UserCredentialCmd(), "json", "list", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Data []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Data) != 2 || doc.Data[1]["username"] != "testuser" {
		t.Fatalf("-F json should emit the response document: %v\n%s", err, out)
	}
}

func TestUserCredentialShow(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/user_credentials/" + testCredentialID: gcsResult(fixtureUserCredential),
	})
	out, err := run(t, UserCredentialCmd(), "text", "show", testEndpointID, testCredentialID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out,
		"ID:              "+testCredentialID,
		"Display Name:    posix_credential",
		"Globus Identity: "+testUsername,
		"Local Username:  testuser",
		"Connector:       POSIX",
		"Invalid:         False",
		"Provisioned:     False",
		`Policies:        {"DATA_TYPE": "posix_user_credential_policies#1.0.0"}`,
	)
}

func TestUserCredentialDelete(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"DELETE /api/user_credentials/" + testCredentialID: fixtureDeletedUserCredential,
	})
	out, err := run(t, UserCredentialCmd(), "text", "delete", testEndpointID, testCredentialID)
	if err != nil {
		t.Fatal(err)
	}
	only(t, m.gcsReqs)
	if strings.TrimSpace(out) != "Deleted User Credential "+testCredentialID {
		t.Errorf("output = %q", out)
	}

	// The message is the service's, not one the CLI makes up.
	m.gcs = routes(t, map[string]string{
		"DELETE /api/user_credentials/" + testCredentialID: strings.Replace(fixtureDeletedUserCredential,
			"Deleted User Credential", "Removed credential", 1),
	})
	if out, err = run(t, UserCredentialCmd(), "text", "delete", testEndpointID, testCredentialID); err != nil {
		t.Fatal(err)
	}
	if out != "Removed credential "+testCredentialID+"\n" {
		t.Errorf("output = %q", out)
	}
	out, err = run(t, UserCredentialCmd(), "json", "delete", testEndpointID, testCredentialID)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["code"] != "success" || doc["detail"] != "success" {
		t.Errorf("-F json should print the response document: %v\n%s", err, out)
	}
}

func TestUserCredentialCreatePosix(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"POST /api/user_credentials": fixtureCreatedUserCredential})

	out, err := run(t, UserCredentialCmd(), "text", "create", "posix", testEndpointID, testGatewayID,
		"user@globus.org", "testuser", "--display-name", "updated_posix_credential")
	if err != nil {
		t.Fatal(err)
	}
	body := only(t, m.gcsReqs).Body
	want := map[string]interface{}{
		"DATA_TYPE":          "user_credential#1.0.0",
		"storage_gateway_id": testGatewayID,
		"identity_id":        testIdentityID,
		"username":           "testuser",
		"display_name":       "updated_posix_credential",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%q] = %v, want %v", k, body[k], v)
		}
	}
	if _, ok := body["policies"]; ok {
		t.Error("posix credentials carry no policies")
	}
	if strings.TrimSpace(out) != "Created User Credential "+testCredentialID {
		t.Errorf("output = %q", out)
	}

	// An identity that does not resolve is omitted (GCS uses the caller).
	m.gcsReqs = nil
	if _, err := run(t, UserCredentialCmd(), "text", "create", "posix", testEndpointID, testGatewayID, "nobody@example.org", "testuser"); err != nil {
		t.Fatal(err)
	}
	body = only(t, m.gcsReqs).Body
	if _, ok := body["identity_id"]; ok {
		t.Errorf("unresolved identity should be omitted, got %v", body)
	}
	if _, ok := body["display_name"]; ok {
		t.Errorf("display_name should be omitted unless given, got %v", body)
	}
}

func TestUserCredentialCreateS3(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"POST /api/user_credentials": fixtureCreatedUserCredential})

	out, err := run(t, UserCredentialCmd(), "json", "create", "s3", testEndpointID, testGatewayID,
		testIdentityID, "testuser", "key_id", "key_secret")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.authReqs) != 0 {
		t.Error("a UUID identity needs no Auth lookup")
	}
	body := only(t, m.gcsReqs).Body
	pol, _ := json.Marshal(body["policies"])
	if string(pol) != `{"DATA_TYPE":"s3_user_credential_policies#1.0.0","s3_key_id":"key_id","s3_secret_key":"key_secret"}` {
		t.Errorf("policies = %s", pol)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["id"] != testCredentialID {
		t.Fatalf("-F json should emit the created credential: %v\n%s", err, out)
	}
}

func TestUserCredentialCreateFromJSON(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"POST /api/user_credentials": fixtureCreatedUserCredential})

	file := filepath.Join(t.TempDir(), "cred.json")
	doc := `{"DATA_TYPE": "user_credential#1.0.0", "storage_gateway_id": "` + testGatewayID +
		`", "identity_id": "` + testIdentityID + `", "username": "testuser",
	  "policies": {"DATA_TYPE": "posix_user_credential_policies#1.0.0"}}`
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{doc, file, "file:" + file} {
		m.gcsReqs = nil
		if _, err := run(t, UserCredentialCmd(), "text", "create", "from-json", testEndpointID, arg); err != nil {
			t.Fatalf("%s: %v", arg, err)
		}
		body := only(t, m.gcsReqs).Body
		if body["username"] != "testuser" || body["storage_gateway_id"] != testGatewayID || body["DATA_TYPE"] != "user_credential#1.0.0" {
			t.Errorf("%s: unexpected body %v", arg, body)
		}
	}

	// The document is sent as given: fields the SDK does not model, nulls,
	// and no DATA_TYPE added.
	m.gcsReqs = nil
	out, err := run(t, UserCredentialCmd(), "text", "create", "from-json", testEndpointID,
		`{"username": "x", "mystery": 12345678901234567890, "display_name": null, "nested": {"a": [1, 2]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(only(t, m.gcsReqs).RawBody); raw != `{"display_name":null,"mystery":12345678901234567890,"nested":{"a":[1,2]},"username":"x"}` {
		t.Errorf("document should be sent as given, got %s", raw)
	}
	if out != "Created User Credential "+testCredentialID+"\n" {
		t.Errorf("text output should be the response message, got %q", out)
	}

	m.gcsReqs = nil
	_, err = run(t, UserCredentialCmd(), "text", "create", "from-json", testEndpointID, `[1, 2]`)
	if err == nil || !strings.Contains(err.Error(), "must be a JSON object") {
		t.Errorf("non-object JSON must be refused, got %v", err)
	}
	if len(m.gcsReqs) != 0 {
		t.Errorf("refused documents must not be sent: %+v", m.gcsReqs)
	}
}

func TestUserCredentialManagerUsesEndpointConsent(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) { return http.StatusOK, gcsResult() }
	if _, err := run(t, GCSCmd(), "text", "user-credential", "list", testEndpointID); err != nil {
		t.Fatal(err)
	}
	if call := m.managerCalls[0]; call.EndpointID != testEndpointID || call.Namespace != globusauth.LoginNamespace {
		t.Errorf("unexpected manager call %+v", call)
	}
}

func TestUserCredentialRejectsCollectionID(t *testing.T) {
	m := newMockServices(t)
	_, err := run(t, GCSCmd(), "text", "user-credential", "list", testGuestID)
	if err == nil || !strings.Contains(err.Error(), "to be a Globus Connect Server v5 Endpoint") {
		t.Fatalf("got %v", err)
	}
	if len(m.gcsReqs) != 0 {
		t.Error("no GCS request should be sent for a collection ID")
	}
}

func TestEndpointUserCredentialAlias(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/user_credentials/" + testCredentialID: gcsResult(fixtureUserCredential),
	})
	// "endpoint user-credential" is the same tree as "gcs user-credential".
	parent := &cobra.Command{Use: "endpoint"}
	parent.AddCommand(UserCredentialCmd())
	out, err := run(t, parent, "text", "user-credential", "show", testEndpointID, testCredentialID)
	if err != nil {
		t.Fatal(err)
	}
	only(t, m.gcsReqs)
	mustContain(t, out, "Local Username:  testuser")
}
