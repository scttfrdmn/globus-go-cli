// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package group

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

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/groups"
)

const (
	testGroupID        = "d3974728-6458-11e4-b72d-123139141556"
	testSubscriptionID = "5e8f6a3a-9b1d-11ee-8c90-0242ac120002"
	// existingPolicies is a realistic GET /groups/{id}/policies document.
	existingPolicies = `{"is_high_assurance":false,"authentication_assurance_timeout":28800,
		"group_visibility":"private","group_members_visibility":"managers",
		"join_requests":false,"signup_fields":["address1"]}`
)

// groupsRequest records one request received by the mock Groups service.
type groupsRequest struct {
	method string
	path   string
	body   map[string]interface{}
}

// useMockGroups points getClient and the raw batch-action requests
// (getBatchConfig) at handler for the duration of the test.
func useMockGroups(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	testConfig := func() *core.Config {
		return &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}}
	}
	orig, origBatch := getClient, getBatchConfig
	getClient = func(ctx context.Context) (*groups.Client, error) {
		return groups.NewClient(ctx, testConfig())
	}
	getBatchConfig = func(context.Context) (*core.Config, error) { return testConfig(), nil }
	t.Cleanup(func() { getClient, getBatchConfig = orig, origBatch })
}

// recordRequests serves policies documents and records every request.
func recordRequests(t *testing.T) *[]groupsRequest {
	t.Helper()
	var reqs []groupsRequest
	useMockGroups(t, func(w http.ResponseWriter, r *http.Request) {
		rec := groupsRequest{method: r.Method, path: r.URL.Path}
		if r.Method != http.MethodGet {
			if err := json.NewDecoder(r.Body).Decode(&rec.body); err != nil {
				t.Errorf("decoding %s body: %v", r.Method, err)
			}
		}
		reqs = append(reqs, rec)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/subscription_admin_verified"):
			_, _ = io.WriteString(w, `{"group_id":"`+testGroupID+`","subscription_admin_verified_id":null}`)
		case strings.HasSuffix(r.URL.Path, "/policies") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, existingPolicies)
		case strings.HasSuffix(r.URL.Path, "/policies") && r.Method == http.MethodPut:
			// Groups answers a policy update with the updated policies.
			_ = json.NewEncoder(w).Encode(rec.body)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	})
	return &reqs
}

// runCmd executes cmd with args in the given output format and returns stdout.
func runCmd(t *testing.T, cmd *cobra.Command, format string, args ...string) (string, error) {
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

func TestSetSubscriptionAdminVerified(t *testing.T) {
	reqs := recordRequests(t)
	out, err := runCmd(t, SetSubscriptionAdminVerifiedCmd(), "text", testGroupID, strings.ToUpper(testSubscriptionID))
	if err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 1 {
		t.Fatalf("expected 1 request, got %d", len(*reqs))
	}
	req := (*reqs)[0]
	if req.method != http.MethodPut || req.path != "/groups/"+testGroupID+"/subscription_admin_verified" {
		t.Errorf("unexpected request %s %s", req.method, req.path)
	}
	if !reflect.DeepEqual(req.body, map[string]interface{}{"subscription_admin_verified_id": testSubscriptionID}) {
		t.Errorf("unexpected body %v (subscription ID should be canonicalized)", req.body)
	}
	if out != "Group subscription verification updated successfully\n" {
		t.Errorf("unexpected output %q", out)
	}
}

func TestSetSubscriptionAdminVerifiedNullAndJSON(t *testing.T) {
	reqs := recordRequests(t)
	out, err := runCmd(t, SetSubscriptionAdminVerifiedCmd(), "json", testGroupID, "NULL")
	if err != nil {
		t.Fatal(err)
	}
	body := (*reqs)[0].body
	if v, ok := body["subscription_admin_verified_id"]; !ok || v != nil {
		t.Errorf("expected explicit null, got %v", body)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if !reflect.DeepEqual(doc, map[string]interface{}{"group_id": testGroupID, "subscription_admin_verified_id": nil}) {
		t.Errorf("unexpected JSON %v", doc)
	}
}

func TestSetSubscriptionAdminVerifiedRejectsBadID(t *testing.T) {
	reqs := recordRequests(t)
	_, err := runCmd(t, SetSubscriptionAdminVerifiedCmd(), "text", testGroupID, "not-a-uuid")
	if err == nil || !strings.Contains(err.Error(), `Expected either a UUID or the special value "null"`) {
		t.Errorf("unexpected error %v", err)
	}
	if len(*reqs) != 0 {
		t.Errorf("no request expected, got %d", len(*reqs))
	}
}

func TestCanonicalUUID(t *testing.T) {
	for _, in := range []string{
		testSubscriptionID,
		strings.ToUpper(testSubscriptionID),
		strings.ReplaceAll(testSubscriptionID, "-", ""),
		"{" + testSubscriptionID + "}",
		"urn:uuid:" + testSubscriptionID,
	} {
		if got, ok := canonicalUUID(in); !ok || got != testSubscriptionID {
			t.Errorf("canonicalUUID(%q) = %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "null", testSubscriptionID + "0", "zz8f6a3a-9b1d-11ee-8c90-0242ac120002"} {
		if _, ok := canonicalUUID(bad); ok {
			t.Errorf("canonicalUUID(%q) should fail", bad)
		}
	}
}

func TestSetPoliciesMergesWithExisting(t *testing.T) {
	reqs := recordRequests(t)
	out, err := runCmd(t, SetPoliciesCmd(), "text", testGroupID,
		"--no-join-requests", "--high-assurance", "--visibility", "Authenticated",
		"--signup-fields", "Institution,field_of_science")
	if err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 2 || (*reqs)[0].method != http.MethodGet || (*reqs)[1].method != http.MethodPut {
		t.Fatalf("expected GET then PUT, got %+v", *reqs)
	}
	put := (*reqs)[1]
	if put.path != "/groups/"+testGroupID+"/policies" {
		t.Errorf("unexpected PUT path %s", put.path)
	}
	want := map[string]interface{}{
		"is_high_assurance":                true,
		"authentication_assurance_timeout": float64(28800),
		"group_visibility":                 "authenticated",
		"group_members_visibility":         "managers",
		"join_requests":                    false,
		"signup_fields":                    []interface{}{"institution", "field_of_science"},
	}
	if !reflect.DeepEqual(put.body, want) {
		t.Errorf("PUT body:\n got  %v\n want %v", put.body, want)
	}
	if out != "Group policies updated successfully\n" {
		t.Errorf("unexpected output %q", out)
	}
}

func TestSetPoliciesJSONAndEmptySignupFields(t *testing.T) {
	reqs := recordRequests(t)
	out, err := runCmd(t, SetPoliciesCmd(), "json", testGroupID, "--signup-fields", "", "--join-requests")
	if err != nil {
		t.Fatal(err)
	}
	put := (*reqs)[1].body
	if fields, ok := put["signup_fields"].([]interface{}); !ok || len(fields) != 0 {
		t.Errorf("expected empty signup_fields list, got %v", put["signup_fields"])
	}
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if doc["join_requests"] != true || doc["group_visibility"] != "private" {
		t.Errorf("unexpected JSON %v", doc)
	}
}

func TestSetPoliciesValidation(t *testing.T) {
	reqs := recordRequests(t)
	for _, args := range [][]string{
		{testGroupID, "--visibility", "public"},
		{testGroupID, "--members-visibility", "everyone"},
		{testGroupID, "--signup-fields", "institution,shoe_size"},
		{testGroupID, "--join-requests", "--no-join-requests"},
		{testGroupID, "--high-assurance", "--no-high-assurance"},
	} {
		if _, err := runCmd(t, SetPoliciesCmd(), "text", args...); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
	if len(*reqs) != 0 {
		t.Errorf("no request expected, got %d", len(*reqs))
	}
}

func TestPoliciesSetKeepsGoPath(t *testing.T) {
	reqs := recordRequests(t)
	out, err := runCmd(t, PolicyCmd(), "text", "set", testGroupID, "--members-visibility", "members")
	if err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 2 || (*reqs)[1].body["group_members_visibility"] != "members" {
		t.Errorf("unexpected requests %+v", *reqs)
	}
	if out != "Successfully updated policies for group "+testGroupID+".\n" {
		t.Errorf("unexpected output %q", out)
	}
}
