// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const (
	// testSubscriptionGroupID is the group that provides testSubscriptionID.
	testSubscriptionGroupID = "6f0fa2ad-41b6-4c0c-8a3c-44d8b31d2e5b"
	// subscriptionInfoDoc is a GET /subscription_info/{id} response, with
	// the restricted subscription_info that route returns.
	subscriptionInfoDoc = `{"group_id":"` + testSubscriptionGroupID + `","subscription_id":"` + testSubscriptionID + `",
		"subscription_info":{"is_high_assurance":true,"is_baa":false,"connectors":{}}}`
	// subscriptionGroupDoc is the providing group, fetched with
	// include=my_memberships.
	subscriptionGroupDoc = `{"name":"University of Chicago, Department of Magical Automata",
		"description":"The finest in machines that go 'ping!' and 'whomp!' and 'bzzt!'",
		"parent_id":null,"id":"` + testSubscriptionGroupID + `","group_type":"plus",
		"enforce_session":true,"session_limit":1800,"session_timeouts":{},
		"my_memberships":[
			{"group_id":"` + testSubscriptionGroupID + `","identity_id":"` + testIdentityID + `","username":"claptrap@globus.org","role":"member","status":"active"},
			{"group_id":"` + testSubscriptionGroupID + `","identity_id":"` + testIdentityID2 + `","username":"other@globus.org","role":"admin","status":"active"}],
		"policies":{"group_visibility":"private","group_members_visibility":"managers",
			"join_requests":false,"signup_fields":["institution","address1"]},
		"subscription_id":"` + testSubscriptionID + `",
		"subscription_info":{"name":"Golems R Us","subscriber_name":"University of Chicago Golem Lab",
			"is_high_assurance":true,"is_baa":false,"connectors":{}}}`
)

// mockResponse is a canned response from the mock Groups service.
type mockResponse struct {
	status int
	body   string
}

// mockGroupsRoutes serves the response for each request path (404 for any
// other) and records every request.
func mockGroupsRoutes(t *testing.T, routes map[string]mockResponse) *[]batchRequest {
	t.Helper()
	var reqs []batchRequest
	useMockGroups(t, func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, batchRequest{method: r.Method, path: r.URL.Path, query: r.URL.Query()})
		resp, ok := routes[r.URL.Path]
		if !ok {
			resp = mockResponse{http.StatusNotFound, `{"code":"NOT_FOUND"}`}
		}
		w.Header().Set("Content-Type", "application/json")
		if resp.status != 0 {
			w.WriteHeader(resp.status)
		}
		_, _ = io.WriteString(w, resp.body)
	})
	return &reqs
}

// subscriptionRecord is the text record of subscriptionInfoDoc.
const subscriptionRecord = "Group ID:        " + testSubscriptionGroupID + "\n" +
	"Subscription ID: " + testSubscriptionID + "\n" +
	"BAA:             False\n" +
	"High Assurance:  True\n"

func TestGetSubscriptionInfoText(t *testing.T) {
	reqs := mockGroupsRoutes(t, map[string]mockResponse{
		"/subscription_info/" + testSubscriptionID: {body: subscriptionInfoDoc},
	})
	out, err := runCmd(t, GetSubscriptionInfoCmd(), "text", strings.ToUpper(testSubscriptionID))
	if err != nil {
		t.Fatal(err)
	}
	if out != subscriptionRecord {
		t.Errorf("output:\n got  %q\n want %q", out, subscriptionRecord)
	}
	if len(*reqs) != 1 || (*reqs)[0].method != http.MethodGet {
		t.Errorf("expected one GET (with the canonical subscription ID), got %+v", *reqs)
	}
}

func TestGetSubscriptionInfoJSON(t *testing.T) {
	mockGroupsRoutes(t, map[string]mockResponse{
		"/subscription_info/" + testSubscriptionID: {body: subscriptionInfoDoc},
	})
	out, err := runCmd(t, GetSubscriptionInfoCmd(), "json", testSubscriptionID)
	if err != nil {
		t.Fatal(err)
	}
	// The document as returned, keys sorted like Python's json.dumps.
	want := `{
  "group_id": "` + testSubscriptionGroupID + `",
  "subscription_id": "` + testSubscriptionID + `",
  "subscription_info": {
    "connectors": {},
    "is_baa": false,
    "is_high_assurance": true
  }
}
`
	if out != want {
		t.Errorf("JSON output:\n got  %s\n want %s", out, want)
	}
}

func TestSubscriptionCommandsRejectBadID(t *testing.T) {
	reqs := mockGroupsRoutes(t, nil)
	for _, cmd := range []func() *cobra.Command{GetSubscriptionInfoCmd, GetBySubscriptionCmd} {
		_, err := runCmd(t, cmd(), "text", "not-a-uuid")
		if want := "Invalid value for 'SUBSCRIPTION_ID': 'not-a-uuid' is not a valid UUID."; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %q", err, want)
		}
	}
	if len(*reqs) != 0 {
		t.Errorf("expected no request, got %+v", *reqs)
	}
}

func TestGetBySubscriptionShowsGroup(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	reqs := mockGroupsRoutes(t, map[string]mockResponse{
		"/subscription_info/" + testSubscriptionID: {body: subscriptionInfoDoc},
		"/groups/" + testSubscriptionGroupID:       {body: subscriptionGroupDoc},
	})
	out, err := runCmd(t, GetBySubscriptionCmd(), "text", testSubscriptionID)
	if err != nil {
		t.Fatal(err)
	}
	want := "Group ID:              " + testSubscriptionGroupID + "\n" +
		"Subscription ID:       " + testSubscriptionID + "\n" +
		"BAA:                   False\n" +
		"High Assurance:        True\n" +
		"Name:                  University of Chicago, Department of Magical Automata\n" +
		"Description:           The finest in machines that go 'ping!' and 'whomp!' and\n" +
		"                       'bzzt!'\n" +
		"Type:                  plus\n" +
		"Visibility:            private\n" +
		"Membership Visibility: managers\n" +
		"Session Enforcement:   strict\n" +
		"Join Requests Allowed: False\n" +
		"Signup Fields:         address1,institution\n" +
		"Roles:                 admin,member\n" +
		"Terms and Conditions:  None\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
	if len(*reqs) != 2 || (*reqs)[1].path != "/groups/"+testSubscriptionGroupID {
		t.Fatalf("expected the subscription then the group, got %+v", *reqs)
	}
	if got := (*reqs)[1].query.Get("include"); got != "my_memberships" {
		t.Errorf("include = %q, want my_memberships", got)
	}
}

func TestGetBySubscriptionGroupNotVisible(t *testing.T) {
	reqs := mockGroupsRoutes(t, map[string]mockResponse{
		"/subscription_info/" + testSubscriptionID: {body: subscriptionInfoDoc},
		"/groups/" + testSubscriptionGroupID:       {status: http.StatusForbidden, body: `{"code":"FORBIDDEN"}`},
	})
	out, err := runCmd(t, GetBySubscriptionCmd(), "text", testSubscriptionID)
	if err != nil {
		t.Fatal(err)
	}
	if out != subscriptionRecord {
		t.Errorf("output:\n got  %q\n want %q", out, subscriptionRecord)
	}
	if len(*reqs) != 2 {
		t.Errorf("expected two requests, got %+v", *reqs)
	}
}

func TestGetBySubscriptionGroupError(t *testing.T) {
	mockGroupsRoutes(t, map[string]mockResponse{
		"/subscription_info/" + testSubscriptionID: {body: subscriptionInfoDoc},
	})
	_, err := runCmd(t, GetBySubscriptionCmd(), "text", testSubscriptionID)
	if err == nil || !strings.HasPrefix(err.Error(), "error getting group: ") {
		t.Errorf("unexpected error %v", err)
	}
}

func TestGetBySubscriptionJSONSkipsGroup(t *testing.T) {
	for _, format := range []string{"json", "unix"} {
		reqs := mockGroupsRoutes(t, map[string]mockResponse{
			"/subscription_info/" + testSubscriptionID: {body: subscriptionInfoDoc},
		})
		out, err := runCmd(t, GetBySubscriptionCmd(), format, testSubscriptionID)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, testSubscriptionGroupID) {
			t.Errorf("%s output lacks the group ID: %q", format, out)
		}
		if len(*reqs) != 1 {
			t.Errorf("%s: expected only the subscription lookup, got %+v", format, *reqs)
		}
	}
}

func TestShowGroupSessionAndTerms(t *testing.T) {
	doc := `{"id":"` + testGroupID + `","name":"g","enforce_session":true,"terms_and_conditions":"Be nice."}`
	mockGroupsRoutes(t, map[string]mockResponse{"/groups/" + testGroupID: {body: doc}})
	out, err := runCmd(t, ShowCmd, "text", testGroupID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Session Enforcement: strict\n", "Terms and Conditions: Be nice.\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}

	mockGroupsRoutes(t, map[string]mockResponse{"/groups/" + testGroupID: {body: `{"id":"` + testGroupID + `"}`}})
	out, err = runCmd(t, ShowCmd, "text", testGroupID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Session Enforcement: not strict\n", "Terms and Conditions: None\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
}
