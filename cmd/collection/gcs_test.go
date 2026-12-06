// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

func TestGCSEndpointShow(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"GET /api/endpoint": gcsResult(gcsEndpointDoc(m.gcsURL))})

	out, err := run(t, GCSCmd(), "text", "endpoint", "show", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	only(t, m.gcsReqs)
	// Python's GCS_ENDPOINT_FIELDS, in order, over upstream's fixture.
	want := strings.Join([]string{
		"Endpoint ID:                  " + testEndpointID,
		"Display Name:                 Happy Fun Endpoint",
		"Allow UDT:                    False",
		"Contact Email:                user@globus.org",
		"Contact Info:                 None",
		"Department:                   None",
		"Description:                  None",
		"Earliest Last Access:         None",
		"GCS Manager URL:              " + m.gcsURL,
		"GridFTP Control Channel Port: 443",
		"Info Link:                    None",
		"Keywords:                     None",
		"Network Use:                  normal",
		"Network Use (Concurrency):    normal",
		"Network Use (Parallelism):    normal",
		"Organization:                 Globus",
		"Public:                       True",
		"Subscription ID:              None",
	}, "\n") + "\n"
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
}

func TestGCSEndpointShowCustomNetworkUse(t *testing.T) {
	m := newMockServices(t)
	doc := fmt.Sprintf(`{"DATA_TYPE": "endpoint#1.2.0", "id": %q, "display_name": "Custom Endpoint",
	  "allow_udt": true, "contact_info": "Room 101", "department": "Research Computing",
	  "description": "Tuned", "earliest_last_access": "2024-03-01", "gcs_manager_url": %q,
	  "gridftp_control_channel_port": null, "info_link": "https://example.org/info",
	  "keywords": ["a", "b"], "network_use": "custom", "preferred_concurrency": 4, "max_concurrency": 8,
	  "preferred_parallelism": 2, "max_parallelism": 6, "organization": "Globus", "public": null,
	  "subscription_id": "1c2e3f4a-5b6d-4e7f-8a9b-0c1d2e3f4a5b"}`, testEndpointID, m.gcsURL)
	m.gcs = routes(t, map[string]string{"GET /api/endpoint": gcsResult(doc)})

	out, err := run(t, GCSCmd(), "text", "endpoint", "show", testEndpointID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out,
		"Allow UDT:                    True",
		"Contact Info:                 Room 101",
		"Department:                   Research Computing",
		"Earliest Last Access:         2024-03-01",
		"GridFTP Control Channel Port: None",
		"Info Link:                    https://example.org/info",
		"Keywords:                     a,b",
		"Network Use:                  custom",
		"Network Use (Concurrency):    Preferred: 4, Max: 8",
		"Network Use (Parallelism):    Preferred: 2, Max: 6",
		// FuzzyBool: a null public is False.
		"Public:                       False",
		"Subscription ID:              1c2e3f4a-5b6d-4e7f-8a9b-0c1d2e3f4a5b",
	)
}

func TestNetworkUseAndDateFormatters(t *testing.T) {
	four, eight := 4, 8
	for _, tc := range []struct {
		level     string
		pref, max *int
		want      string
	}{
		{"custom", &four, &eight, "Preferred: 4, Max: 8"},
		{"aggressive", nil, nil, "aggressive"},
		{"normal", nil, &eight, "normal"},
		{"custom", nil, &eight, "['custom', None, 8]"},
		{"", nil, nil, "[None, None, None]"},
	} {
		if got := networkUse(tc.level, tc.pref, tc.max); got != tc.want {
			t.Errorf("networkUse(%q) = %q, want %q", tc.level, got, tc.want)
		}
	}
	for in, want := range map[string]string{
		"":                    "None",
		"2024-03-01":          "2024-03-01",
		"2024-03-01T10:20:30": "2024-03-01 10:20:30",
		"not a date":          "not a date",
	} {
		if got := pyDate(in); got != want {
			t.Errorf("pyDate(%q) = %q, want %q", in, got, want)
		}
	}
	// Connectors come from the SDK's ConnectorTable (IDs case-insensitive).
	for in, want := range map[string]string{
		"7643E831-5F6C-4B47-A07F-8EE90F401D23": "S3",
		posixConnectorID:                       "POSIX",
		"00000000-0000-0000-0000-000000000000": "UNKNOWN (00000000-0000-0000-0000-000000000000)",
		"":                                     "",
	} {
		if got := connectorName(in); got != want {
			t.Errorf("connectorName(%q) = %q, want %q", in, got, want)
		}
	}
	// The Array formatter: null is None, [] is empty.
	if joinList(nil) != "None" || joinList([]string{}) != "" || sortedList([]string{"b", "a"}) != "a,b" || sortedList(nil) != "None" {
		t.Error("joinList/sortedList should tell null from []")
	}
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
	m.gcs = routes(t, map[string]string{"PATCH /api/endpoint": gcsUpdateEndpointResult(m.gcsURL, true)})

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
	mustContain(t, out, "Endpoint ID:", testEndpointID, "Display Name:", "Happy Fun Endpoint",
		"GridFTP Control Channel Port: 443")

	// -F json prints the endpoint document GCS returned, as given.
	out, err = run(t, GCSCmd(), "json", "endpoint", "update", testEndpointID, "--display-name", "x")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if doc["DATA_TYPE"] != "endpoint#1.2.0" || doc["gridftp_control_channel_port"] != float64(443) {
		t.Errorf("-F json should print the updated endpoint, got %v", doc)
	}
	if v, ok := doc["subscription_id"]; !ok || v != nil {
		t.Errorf("-F json should keep the document's null fields, got %v", doc)
	}
}

func TestGCSEndpointUpdateSendsNullsAndEmpties(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"PATCH /api/endpoint": gcsUpdateEndpointResult(m.gcsURL, true)})

	for _, port := range []string{"null"} {
		m.gcsReqs = nil
		_, err := run(t, GCSCmd(), "text", "endpoint", "update", testEndpointID,
			"--subscription-id", "NULL", "--gridftp-control-channel-port", port,
			"--keywords", "", "--description", "", "--info-link", "https://example.org")
		if err != nil {
			t.Fatal(err)
		}
		body := only(t, m.gcsReqs).Body
		for _, key := range []string{"subscription_id", "gridftp_control_channel_port"} {
			if v, ok := body[key]; !ok || v != nil {
				t.Errorf("port %q: %s should be sent as null, body %v", port, key, body)
			}
		}
		if body["DATA_TYPE"] != "endpoint#1.1.0" {
			t.Errorf("a null gridftp_control_channel_port still needs endpoint#1.1.0, got %v", body["DATA_TYPE"])
		}
		if kw, ok := body["keywords"].([]interface{}); !ok || len(kw) != 0 {
			t.Errorf(`--keywords "" should send [], got %v`, body["keywords"])
		}
		if v, ok := body["description"]; !ok || v != "" {
			t.Errorf(`--description "" should be sent as given, got %v`, body)
		}
		if body["info_link"] != "https://example.org" {
			t.Errorf("info_link = %v", body["info_link"])
		}
	}
}

func TestGCSEndpointUpdateRejectsEmptyPort(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"PATCH /api/endpoint": gcsUpdateEndpointResult(m.gcsURL, true)})
	_, err := run(t, GCSCmd(), "text", "endpoint", "update", testEndpointID, "--gridftp-control-channel-port", "")
	if err == nil || !strings.Contains(err.Error(), `not a valid integer or the string "null"`) {
		t.Fatalf("an empty port should be rejected like Python, got %v", err)
	}
	if len(m.gcsReqs) != 0 {
		t.Errorf("nothing should be sent, got %d request(s)", len(m.gcsReqs))
	}
}

func TestGCSEndpointUpdateWithoutEndpointInResponse(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{"PATCH /api/endpoint": gcsUpdateEndpointResult(m.gcsURL, false)})
	out, err := run(t, GCSCmd(), "json", "endpoint", "update", testEndpointID, "--organization", "Globus")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("-F json is not JSON: %v\n%s", err, out)
	}
	if doc["message"] != "Updated endpoint "+testEndpointID || doc["code"] != "success" {
		t.Errorf("-F json should fall back to the envelope, got %v", doc)
	}
}

func TestGCSEndpointUpdateValidation(t *testing.T) {
	m := newMockServices(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--network-use", "custom", "--max-concurrency", "8"}, "When network-use is set to custom"},
		{[]string{"--subscription-id", "nope"}, "is not a valid Subscription ID"},
		{[]string{"--gridftp-control-channel-port", "high"}, `high is not a valid integer or the string "null"`},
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

func TestGCSEndpointSetSubscriptionID(t *testing.T) {
	const sub = "1c2e3f4a-5b6d-4e7f-8a9b-0c1d2e3f4a5b"
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) {
		if r.Method != http.MethodPut || r.Path != "/api/endpoint/subscription_id" {
			t.Errorf("unexpected GCS request %s %s", r.Method, r.Path)
		}
		return http.StatusOK, fmt.Sprintf(`{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [],
		  "detail": "success", "has_next_page": false, "http_response_code": 200,
		  "message": "Updated subscription for endpoint %s"}`, testEndpointID)
	}

	for _, tc := range []struct {
		arg  string
		want interface{}
	}{
		{sub, sub},
		{"{" + strings.ToUpper(strings.ReplaceAll(sub, "-", "")) + "}", sub}, // canonicalized, as Python's uuid.UUID
		{"DEFAULT", "DEFAULT"},
		{"default", "DEFAULT"},
		{"null", nil},
		{"NULL", nil},
	} {
		m.gcsReqs = nil
		out, err := run(t, GCSCmd(), "text", "endpoint", "set-subscription-id", testEndpointID, tc.arg)
		if err != nil {
			t.Fatalf("%s: %v", tc.arg, err)
		}
		body := only(t, m.gcsReqs).Body
		if v, ok := body["subscription_id"]; !ok || v != tc.want || body["DATA_TYPE"] != "endpoint_subscription#1.0.0" {
			t.Errorf("%s: body %v, want subscription_id %v", tc.arg, body, tc.want)
		}
		if out != "Updated subscription for endpoint "+testEndpointID+"\n" {
			t.Errorf("%s: text output should be the response message, got %q", tc.arg, out)
		}
	}

	out, err := run(t, GCSCmd(), "json", "endpoint", "set-subscription-id", testEndpointID, "null")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["code"] != "success" || doc["http_response_code"] != float64(200) {
		t.Errorf("-F json should print the response document: %v\n%s", err, out)
	}
}

func TestGCSEndpointSetSubscriptionIDValidation(t *testing.T) {
	m := newMockServices(t)
	_, err := run(t, GCSCmd(), "text", "endpoint", "set-subscription-id", testEndpointID, "mine")
	want := `Invalid value for 'SUBSCRIPTION_ID': mine is invalid. Expected either a UUID or the special values "DEFAULT" or "null"`
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	if _, err := run(t, GCSCmd(), "text", "endpoint", "set-subscription-id", "nope", "null"); err == nil ||
		!strings.Contains(err.Error(), "Invalid value for 'ENDPOINT_ID'") {
		t.Errorf("ENDPOINT_ID must be a UUID, got %v", err)
	}
	if _, err := run(t, GCSCmd(), "text", "endpoint", "set-subscription-id", testMappedID, "null"); err == nil ||
		!strings.Contains(err.Error(), "to be a Globus Connect Server v5 Endpoint") {
		t.Errorf("a collection ID must be refused, got %v", err)
	}
	if len(m.gcsReqs) != 0 {
		t.Errorf("invalid arguments must not reach GCS: %+v", m.gcsReqs)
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
	// The username is resolved to an ID, and the created role's principal
	// back to a username.
	if len(m.authReqs) != 2 || m.authReqs[0].Query.Get("usernames") != "user@globus.org" || m.authReqs[1].Query.Get("ids") != testIdentityID {
		t.Errorf("expected the username's then the principal's lookup, got %+v", m.authReqs)
	}
	body := only(t, m.gcsReqs).Body
	if body["DATA_TYPE"] != "role#1.0.0" || body["role"] != "administrator" || body["principal"] != "urn:globus:auth:identity:"+testIdentityID {
		t.Errorf("unexpected body %v", body)
	}
	mustContain(t, out, "ID:", testRoleID, "Role:", "administrator", "Principal: "+testUsername)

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
	mustContain(t, out, "ID", "Role", "Principal", testRoleID, "owner", "administrator", testUsername,
		"Globus Group (fdb38a24-03c1-11e3-86f7-12313809f035)")
}

func TestGCSEndpointRoleShowAndDelete(t *testing.T) {
	m := newMockServices(t)
	m.gcs = routes(t, map[string]string{
		"GET /api/roles/" + testRoleID:    gcsResult(roleDoc(testRoleID, "administrator", "urn:globus:auth:identity:"+testIdentityID, nil)),
		"DELETE /api/roles/" + testRoleID: deletedRoleResult,
	})
	out, err := run(t, GCSCmd(), "text", "endpoint", "role", "show", testEndpointID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, out, "Role:      administrator")
	// The Python CLI prints the response message for an endpoint role.
	out, err = run(t, GCSCmd(), "text", "endpoint", "role", "delete", testEndpointID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	if out != "Deleted role "+testRoleID+"\n" || m.gcsReqs[1].Method != http.MethodDelete {
		t.Errorf("output = %q, requests %+v", out, m.gcsReqs)
	}
	out, err = run(t, GCSCmd(), "json", "endpoint", "role", "delete", testEndpointID, testRoleID)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["message"] != "Deleted role "+testRoleID {
		t.Errorf("-F json should print the response document: %v\n%s", err, out)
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

func TestClassifyUsesEntityType(t *testing.T) {
	for _, tc := range []struct {
		ep   transfer.Endpoint
		want entityKind
	}{
		{transfer.Endpoint{EntityType: "GCSv5_endpoint"}, kindGCSv5Endpoint},
		{transfer.Endpoint{EntityType: "GCSv5_mapped_collection"}, kindGCSv5Mapped},
		{transfer.Endpoint{EntityType: "GCSv5_guest_collection"}, kindGCSv5Guest},
		{transfer.Endpoint{EntityType: "GCP_mapped_collection"}, kindGCPMapped},
		{transfer.Endpoint{EntityType: "GCP_guest_collection"}, kindGCPGuest},
		{transfer.Endpoint{EntityType: "GCSv4_host"}, kindGCSv4Host},
		{transfer.Endpoint{EntityType: "GCSv4_share"}, kindGCSv4Share},
		{transfer.Endpoint{EntityType: "GCSv9_mystery", GCSManagerURL: "https://x"}, kindUnrecognized},
		// entity_type wins over the GCSv5 fields.
		{transfer.Endpoint{EntityType: "GCSv5_guest_collection", GCSManagerURL: "https://x"}, kindGCSv5Guest},
		// Without entity_type, the GCSv5 fields decide.
		{transfer.Endpoint{}, kindUnrecognized},
		{transfer.Endpoint{GCSManagerURL: "https://x"}, kindGCSv5Endpoint},
		{transfer.Endpoint{GCSManagerURL: "https://x", NonFunctionalEndpointID: "e"}, kindGCSv5Mapped},
		{transfer.Endpoint{GCSManagerURL: "https://x", NonFunctionalEndpointID: "e", MappedCollectionID: "m"}, kindGCSv5Guest},
	} {
		if got := classify(&tc.ep); got != tc.want {
			t.Errorf("classify(%+v) = %v, want %v", tc.ep, got, tc.want)
		}
	}
}

func TestWrongEntityTypeUsesPythonNiceName(t *testing.T) {
	m := newMockServices(t)
	const gcp = "0b9f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	m.transferDocs[gcp] = fmt.Sprintf(`{"DATA_TYPE": "endpoint", "id": %q, "entity_type": "GCP_mapped_collection",
	  "gcs_manager_url": null, "non_functional": false, "high_assurance": false, "public": false}`, gcp)
	_, err := run(t, GCSCmd(), "text", "endpoint", "show", gcp)
	want := fmt.Sprintf("Expected %s to be a Globus Connect Server v5 Endpoint. Instead, found it was of type 'Globus Connect Personal Mapped Collection'.", gcp)
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestGCSCommandsRejectCollectionIDForEndpoint(t *testing.T) {
	newMockServices(t)
	_, err := run(t, GCSCmd(), "text", "storage-gateway", "list", testGuestID)
	if err == nil || !strings.Contains(err.Error(), "to be a Globus Connect Server v5 Endpoint") {
		t.Fatalf("got %v", err)
	}
}
