// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestGCSEndpointShow(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"GET /api/endpoint": gcsResult(gcsEndpointDoc(m.gcsURL))})

	out, err := run(t, GCSCmd(), "text", "endpoint", "show", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	only(t, m.gcsReqs)
	mustContain(t, out,
		"Endpoint ID:", testEndpointID,
		"Display Name:", "Happy Fun Endpoint",
		"Contact Email:", "user@globus.org",
		"GCS Manager URL:", m.gcsURL,
		"Network Use:               normal",
		"Network Use (Concurrency): normal",
		"Network Use (Parallelism): normal",
		"Organization:", "Globus",
		"Public:                    True",
		"Subscription ID:           None",
	)
}

func TestGCSEndpointShowRequiresEndpoint(t *testing.T) {
	newMockServices(t)
	_, err := run(t, GCSCmd(), "text", "endpoint", "show", testMappedID)
	want := fmt.Sprintf("Expected %s to be a Globus Connect Server v5 Endpoint. Instead, found it was of type 'Globus Connect Server v5 Mapped Collection'.", testMappedID)
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestGCSEndpointUpdate(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"PATCH /api/endpoint": gcsResult(gcsEndpointDoc(m.gcsURL))})

	out, err := run(t, GCSCmd(), "text", "endpoint", "update", testEndpointID,
		"--display-name", "Happy Fun Endpoint", "--allow-udt", "false", "--gridftp-control-channel-port", "443",
		"--network-use", "custom", "--max-concurrency", "8", "--preferred-concurrency", "4",
		"--max-parallelism", "6", "--preferred-parallelism", "2",
		"--keywords", "a,b", "--private", "--subscription-id", "DEFAULT")
	if err != nil {
		t.Fatal(err)
	}
	req := only(t, m.gcsReqs)
	if req.Query.Get("include") != "endpoint" {
		t.Errorf("update should request include=endpoint, got %v", req.Query)
	}
	want := map[string]interface{}{
		"DATA_TYPE":                    "endpoint#1.1.0",
		"display_name":                 "Happy Fun Endpoint",
		"allow_udt":                    false,
		"gridftp_control_channel_port": float64(443),
		"network_use":                  "custom",
		"max_concurrency":              float64(8),
		"preferred_concurrency":        float64(4),
		"max_parallelism":              float64(6),
		"preferred_parallelism":        float64(2),
		"public":                       false,
		"subscription_id":              "DEFAULT",
	}
	for k, v := range want {
		if req.Body[k] != v {
			t.Errorf("body[%q] = %v, want %v", k, req.Body[k], v)
		}
	}
	if fmt.Sprint(req.Body["keywords"]) != "[a b]" {
		t.Errorf("keywords = %v", req.Body["keywords"])
	}
	if _, ok := req.Body["contact_email"]; ok {
		t.Error("options not given must not be sent")
	}
	mustContain(t, out, "Endpoint ID:", testEndpointID, "Display Name:", "Happy Fun Endpoint")
}

func TestGCSEndpointUpdateValidation(t *testing.T) {
	m := newMockServices(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--network-use", "custom", "--max-concurrency", "8"}, "When network-use is set to custom"},
		{[]string{"--subscription-id", "null"}, "explicit null"},
		{[]string{"--subscription-id", "nope"}, "is not a valid Subscription ID"},
		{[]string{"--allow-udt", "maybe"}, "is not a valid boolean"},
		{[]string{"--public", "--private"}, "mutually exclusive"},
	} {
		_, err := run(t, GCSCmd(), "text", append([]string{"endpoint", "update", testEndpointID}, tc.args...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
	if len(m.gcsReqs) != 0 {
		t.Errorf("invalid options must not reach GCS: %+v", m.gcsReqs)
	}
}

func TestGCSEndpointRoleCreateResolvesPrincipal(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) {
		if r.Method != http.MethodPost || r.Path != "/api/roles" {
			t.Errorf("unexpected GCS request %s %s", r.Method, r.Path)
		}
		p, _ := r.Body["principal"].(string)
		role, _ := r.Body["role"].(string)
		return http.StatusOK, gcsResult(roleDoc(testRoleID, role, p, nil))
	}

	out, err := run(t, GCSCmd(), "text", "endpoint", "role", "create", testEndpointID, "administrator", "user@globus.org")
	if err != nil {
		t.Fatal(err)
	}
	if ar := only(t, m.authReqs); ar.Path != "/api/identities" || ar.Query.Get("usernames") != "user@globus.org" {
		t.Errorf("username should be resolved via Auth, got %+v", ar)
	}
	body := only(t, m.gcsReqs).Body
	if body["DATA_TYPE"] != "role#1.0.0" || body["role"] != "administrator" || body["principal"] != "urn:globus:auth:identity:"+testIdentityID {
		t.Errorf("unexpected body %v", body)
	}
	mustContain(t, out, "ID:", testRoleID, "Role:", "administrator", "Principal:", "urn:globus:auth:identity:"+testIdentityID)

	group := "fdb38a24-03c1-11e3-86f7-12313809f035"
	m.gcsReqs, m.authReqs = nil, nil
	if _, err := run(t, GCSCmd(), "text", "endpoint", "role", "create", testEndpointID, "activity_monitor", group, "--principal-type", "group"); err != nil {
		t.Fatal(err)
	}
	if got := only(t, m.gcsReqs).Body["principal"]; got != "urn:globus:groups:id:"+group {
		t.Errorf("group principal = %v", got)
	}
	if len(m.authReqs) != 0 {
		t.Error("a group UUID needs no Auth lookup")
	}

	if _, err := run(t, GCSCmd(), "text", "endpoint", "role", "create", testEndpointID, "owner", group); err == nil ||
		!strings.Contains(err.Error(), "Invalid value for 'ROLE'") {
		t.Errorf("owner is not a creatable endpoint role, got %v", err)
	}
}

func TestGCSEndpointRoleListPaginates(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) {
		if r.Query.Get("include") != "all_roles" {
			t.Errorf("--all-roles should send include=all_roles, got %v", r.Query)
		}
		if r.Query.Get("marker") == "" {
			return http.StatusOK, gcsPage(true, "next", roleDoc(testRoleID, "owner", "urn:globus:auth:identity:"+testIdentityID, nil))
		}
		return http.StatusOK, gcsPage(false, "", roleDoc("b2d3e4f5-6a7b-4c8d-9e0f-1a2b3c4d5e6f", "administrator", "urn:globus:groups:id:fdb38a24-03c1-11e3-86f7-12313809f035", nil))
	}
	out, err := run(t, GCSCmd(), "json", "endpoint", "role", "list", testEndpointID, "--all-roles")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Data []map[string]interface{} `json:"DATA"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Data) != 2 {
		t.Fatalf("-F json should emit both pages under DATA: %v\n%s", err, out)
	}

	out, err = run(t, GCSCmd(), "text", "endpoint", "role", "list", testEndpointID, "--all-roles")
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "ID", "Role", "Principal", testRoleID, "owner", "administrator", "urn:globus:groups:id:")
}

func TestGCSEndpointRoleShowAndDelete(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/roles/" + testRoleID:    gcsResult(roleDoc(testRoleID, "administrator", "urn:globus:auth:identity:"+testIdentityID, nil)),
		"DELETE /api/roles/" + testRoleID: `{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [], "http_response_code": 200}`,
	})
	out, err := run(t, GCSCmd(), "text", "endpoint", "role", "show", testEndpointID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "Role:      administrator")
	out, err = run(t, GCSCmd(), "text", "endpoint", "role", "delete", testEndpointID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "success" || m.gcsReqs[1].Method != http.MethodDelete {
		t.Errorf("output = %q, requests %+v", out, m.gcsReqs)
	}
}

func TestStorageGatewayListPythonFields(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/storage_gateways": gcsResult(fixtureStorageGateway1, fixtureStorageGateway2),
	})
	// Mounted as both "gcs storage-gateway" and "endpoint storage-gateway".
	out, err := run(t, StorageGatewayCmd(), "text", "list", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "ID", "DisplayName", "HighAssurance", "AllowedDomains",
		"a0cbde58-0183-11ea-92bd-9cb6d0d9fd63", "example gateway 1", "False", "example.edu",
		"a.example.org,example.edu")
	if strings.Contains(out, "ConnectorID") {
		t.Error("the Python CLI does not show the connector")
	}

	out, err = run(t, GCSCmd(), "json", "storage-gateway", "list", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Data []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Data) != 2 {
		t.Fatalf("-F json should emit the response document: %v\n%s", err, out)
	}
}

func TestGCSCommandsRejectCollectionIDForEndpoint(t *testing.T) {
	newMockServices(t)
	_, err := run(t, GCSCmd(), "text", "storage-gateway", "list", testGuestID)
	if err == nil || !strings.Contains(err.Error(), "to be a Globus Connect Server v5 Endpoint") {
		t.Fatalf("got %v", err)
	}
}
