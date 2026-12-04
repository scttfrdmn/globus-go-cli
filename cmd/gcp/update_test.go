// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package gcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

const (
	testCollectionID = "c6a6f0d4-1a2b-4c3d-9e8f-0123456789ab"
	updatedResponse  = `{"DATA_TYPE":"result","code":"Updated","message":"Endpoint updated successfully",` +
		`"request_id":"6aZjzldyM","resource":"/v0.10/endpoint/` + testCollectionID + `"}`
)

// capturedRequest records what the mock Transfer service received.
type capturedRequest struct {
	method string
	path   string
	body   map[string]interface{}
}

// useMockTransfer points getClient at a server that records each request and
// replies with status and body.
func useMockTransfer(t *testing.T, status int, body string) *capturedRequest {
	t.Helper()
	got := &capturedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path = r.Method, r.URL.Path
		got.body = nil
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&got.body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	orig := getClient
	getClient = func(ctx context.Context) (*transfer.Client, error) {
		return transfer.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getClient = orig })
	return got
}

// runGCP executes "gcp ARGS..." in the given output format and returns stdout.
func runGCP(t *testing.T, format string, args ...string) (string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	cmd := GCPCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestUpdateMappedBuildsDocument(t *testing.T) {
	got := useMockTransfer(t, http.StatusOK, updatedResponse)
	out, err := runGCP(t, "text", "update", "mapped", testCollectionID,
		"--display-name", "My Laptop", "--description", "", "--keywords", "laptop,home",
		"--verify", "FORCE", "--private", "--no-force-encryption",
		"--subscription-admin-verified", "yes", "--subscription-id", "a1b2c3d4-0000-4000-8000-000000000001",
		"--user-message", "hello", "--user-message-link", "https://example.org/notice")
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPut || got.path != "/v0.10/endpoint/"+testCollectionID {
		t.Errorf("unexpected request %s %s", got.method, got.path)
	}
	want := map[string]interface{}{
		"DATA_TYPE":                   "endpoint",
		"is_globus_connect":           true,
		"display_name":                "My Laptop",
		"description":                 nil,
		"keywords":                    "laptop,home",
		"force_verify":                true,
		"disable_verify":              false,
		"public":                      false,
		"force_encryption":            false,
		"subscription_admin_verified": true,
		"subscription_id":             "a1b2c3d4-0000-4000-8000-000000000001",
		"user_message":                "hello",
		"user_message_link":           "https://example.org/notice",
	}
	if !reflect.DeepEqual(got.body, want) {
		t.Errorf("request body:\n got  %v\n want %v", got.body, want)
	}
	if out != "Endpoint updated successfully\n" {
		t.Errorf("unexpected output %q", out)
	}
}

func TestUpdateMappedSendsOnlyChangedFields(t *testing.T) {
	got := useMockTransfer(t, http.StatusOK, updatedResponse)
	if _, err := runGCP(t, "text", "update", "mapped", testCollectionID, "--public"); err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"DATA_TYPE": "endpoint", "is_globus_connect": true, "public": true}
	if !reflect.DeepEqual(got.body, want) {
		t.Errorf("request body = %v, want %v", got.body, want)
	}
}

func TestUpdateGuestActivityNotificationsAndJSON(t *testing.T) {
	got := useMockTransfer(t, http.StatusOK, updatedResponse)
	out, err := runGCP(t, "json", "update", "guest", testCollectionID,
		"--activity-notifications", "Destination, failed", "--contact-email", "ops@example.org", "--force-encryption")
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPut || got.path != "/v0.10/endpoint/"+testCollectionID {
		t.Errorf("unexpected request %s %s", got.method, got.path)
	}
	if _, ok := got.body["is_globus_connect"]; ok {
		t.Error("guest update must not send is_globus_connect")
	}
	if got.body["DATA_TYPE"] != "endpoint" || got.body["contact_email"] != "ops@example.org" || got.body["force_encryption"] != true {
		t.Errorf("unexpected body %v", got.body)
	}
	policy, _ := got.body["guest_collection_activity_notification_policy"].(map[string]interface{})
	if !reflect.DeepEqual(policy, map[string]interface{}{
		"status":       []interface{}{"FAILED"},
		"transfer_use": []interface{}{"destination"},
	}) {
		t.Errorf("activity policy = %v", got.body["guest_collection_activity_notification_policy"])
	}

	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if doc["code"] != "Updated" || doc["request_id"] != "6aZjzldyM" {
		t.Errorf("JSON output should be the service document, got %v", doc)
	}
}

func TestUpdateGuestClearsActivityNotifications(t *testing.T) {
	got := useMockTransfer(t, http.StatusOK, updatedResponse)
	if _, err := runGCP(t, "text", "update", "guest", testCollectionID, "--activity-notifications", ""); err != nil {
		t.Fatal(err)
	}
	v, ok := got.body["guest_collection_activity_notification_policy"]
	if !ok || v != nil {
		t.Errorf("expected explicit null policy, got %v (present=%v)", v, ok)
	}
}

func TestUpdateGuestRejectsMappedOnlyFlags(t *testing.T) {
	useMockTransfer(t, http.StatusOK, updatedResponse)
	for _, flag := range []string{"--public", "--user-message=x", "--subscription-id=x"} {
		if _, err := runGCP(t, "text", "update", "guest", testCollectionID, flag); err == nil {
			t.Errorf("guest update should reject %s", flag)
		}
	}
}

func TestUpdateValidation(t *testing.T) {
	useMockTransfer(t, http.StatusOK, updatedResponse)
	cases := [][]string{
		{"update", "mapped", testCollectionID, "--verify", "sometimes"},
		{"update", "mapped", testCollectionID, "--subscription-admin-verified", "maybe"},
		{"update", "mapped", testCollectionID, "--user-message-link", "ftp://example.org"},
		{"update", "mapped", testCollectionID, "--public", "--private"},
		{"update", "guest", testCollectionID, "--activity-notifications", "all,failed"},
		{"update", "guest", testCollectionID, "--activity-notifications", "weekly"},
	}
	for _, args := range cases {
		if _, err := runGCP(t, "text", args...); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
}

func TestParseActivityNotifications(t *testing.T) {
	cases := map[string]map[string][]string{
		"all":                  {"status": {"FAILED", "SUCCEEDED"}, "transfer_use": {"destination", "source"}},
		"succeeded":            {"status": {"SUCCEEDED"}, "transfer_use": {"destination", "source"}},
		"source":               {"status": {"FAILED", "SUCCEEDED"}, "transfer_use": {"source"}},
		"SOURCE,FAILED,source": {"status": {"FAILED"}, "transfer_use": {"source"}},
	}
	for in, want := range cases {
		got, err := parseActivityNotifications(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
	if got, err := parseActivityNotifications(""); err != nil || got != nil {
		t.Errorf(`"": got %v, %v; want nil policy`, got, err)
	}
}

func TestSetSubscriptionAdminVerified(t *testing.T) {
	resp := `{"DATA_TYPE":"result","code":"Updated","message":"Endpoint updated successfully",` +
		`"request_id":"SKWMqNWyv","resource":"/v0.10/endpoint/` + testCollectionID + `/subscription_admin_verified"}`
	got := useMockTransfer(t, http.StatusOK, resp)
	out, err := runGCP(t, "text", "set-subscription-admin-verified", testCollectionID, "False")
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPut || got.path != "/v0.10/endpoint/"+testCollectionID+"/subscription_admin_verified" {
		t.Errorf("unexpected request %s %s", got.method, got.path)
	}
	if !reflect.DeepEqual(got.body, map[string]interface{}{"subscription_admin_verified": false}) {
		t.Errorf("unexpected body %v", got.body)
	}
	if out != "Endpoint updated successfully\n" {
		t.Errorf("unexpected output %q", out)
	}

	out, err = runGCP(t, "json", "set-subscription-admin-verified", testCollectionID, "1")
	if err != nil {
		t.Fatal(err)
	}
	if got.body["subscription_admin_verified"] != true || !strings.Contains(out, `"request_id": "SKWMqNWyv"`) {
		t.Errorf("body %v, output %s", got.body, out)
	}
}

func TestSetSubscriptionAdminVerifiedErrors(t *testing.T) {
	useMockTransfer(t, http.StatusBadRequest, `{"code":"BadRequest","message":"The collection must be associated with a subscription to set subscription_admin_verified","request_id":"NPjnXpSD6"}`)
	if _, err := runGCP(t, "text", "set-subscription-admin-verified", testCollectionID, "true"); err == nil ||
		!strings.Contains(err.Error(), "must be associated with a subscription") {
		t.Errorf("expected service error, got %v", err)
	}
	if _, err := runGCP(t, "text", "set-subscription-admin-verified", testCollectionID, "verified"); err == nil {
		t.Error("expected error for non-boolean STATUS")
	}
}
