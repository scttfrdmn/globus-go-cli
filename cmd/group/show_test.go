// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"net/http"
	"strings"
	"testing"
)

// baseGroupDoc is the globus-sdk testing fixture BASE_GROUP_DOC (get_group,
// default): a group without a subscription, fetched with
// include=my_memberships.
const baseGroupDoc = `{"name":"Claptrap's Rough Riders","description":"No stairs allowed.",
	"parent_id":null,"id":"` + testGroupID + `","group_type":"regular",
	"enforce_session":false,"session_limit":28800,"session_timeouts":{},
	"my_memberships":[{"group_id":"` + testGroupID + `","identity_id":"` + testIdentityID + `",
		"username":"claptrap@globus.org","role":"member","status":"active"}],
	"policies":{"group_visibility":"private","group_members_visibility":"managers"},
	"subscription_id":null,"subscription_info":null}`

func TestShowGroupText(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	reqs := mockGroupsRoutes(t, map[string]mockResponse{"/groups/" + testGroupID: {body: baseGroupDoc}})
	out, err := runCmd(t, ShowCmd, "text", strings.ToUpper(testGroupID))
	if err != nil {
		t.Fatal(err)
	}
	// GROUP_FIELDS: no subscription fields.
	want := "Group ID:              " + testGroupID + "\n" +
		"Name:                  Claptrap's Rough Riders\n" +
		"Description:           No stairs allowed.\n" +
		"Type:                  regular\n" +
		"Visibility:            private\n" +
		"Membership Visibility: managers\n" +
		"Session Enforcement:   not strict\n" +
		"Join Requests Allowed: None\n" +
		"Signup Fields:         None\n" +
		"Roles:                 member\n" +
		"Terms and Conditions:  None\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
	if len(*reqs) != 1 || (*reqs)[0].method != http.MethodGet || (*reqs)[0].path != "/groups/"+testGroupID {
		t.Fatalf("expected one GET of the canonical group ID, got %+v", *reqs)
	}
	if got := (*reqs)[0].query.Get("include"); got != "my_memberships" {
		t.Errorf("include = %q, want my_memberships", got)
	}
}

func TestShowGroupWithSubscription(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	mockGroupsRoutes(t, map[string]mockResponse{"/groups/" + testSubscriptionGroupID: {body: subscriptionGroupDoc}})
	out, err := runCmd(t, ShowCmd, "text", testSubscriptionGroupID)
	if err != nil {
		t.Fatal(err)
	}
	// GROUP_FIELDS_W_SUBSCRIPTION, as get-by-subscription shows it.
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
}

func TestShowGroupTerms(t *testing.T) {
	doc := `{"id":"` + testGroupID + `","name":"g","enforce_session":true,"terms_and_conditions":"Be nice."}`
	mockGroupsRoutes(t, map[string]mockResponse{"/groups/" + testGroupID: {body: doc}})
	out, err := runCmd(t, ShowCmd, "text", testGroupID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Session Enforcement:   strict\n", "Terms and Conditions:  Be nice.\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
	for _, gone := range []string{"Member Count", "Is Group Admin", "Public Group", "Created", "Subscription ID"} {
		if strings.Contains(out, gone) {
			t.Errorf("output shows %q:\n%s", gone, out)
		}
	}
}

func TestShowGroupJSON(t *testing.T) {
	doc := `{"id":"` + testGroupID + `","name":"g","session_limit":28800,"subscription_id":null,
		"session_timeouts":{},"policies":{"join_requests":false}}`
	mockGroupsRoutes(t, map[string]mockResponse{"/groups/" + testGroupID: {body: doc}})
	out, err := runCmd(t, ShowCmd, "json", testGroupID)
	if err != nil {
		t.Fatal(err)
	}
	// The document as returned, keys sorted like Python's json.dumps, with
	// nulls and empty objects kept.
	want := `{
  "id": "` + testGroupID + `",
  "name": "g",
  "policies": {
    "join_requests": false
  },
  "session_limit": 28800,
  "session_timeouts": {},
  "subscription_id": null
}
`
	if out != want {
		t.Errorf("JSON output:\n got  %s\n want %s", out, want)
	}
}

func TestShowGroupRejectsBadID(t *testing.T) {
	reqs := mockGroupsRoutes(t, nil)
	_, err := runCmd(t, ShowCmd, "text", "not-a-uuid")
	if want := "Invalid value for 'GROUP_ID': 'not-a-uuid' is not a valid UUID."; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
	if len(*reqs) != 0 {
		t.Errorf("expected no request, got %+v", *reqs)
	}
}

func TestShowGroupError(t *testing.T) {
	mockGroupsRoutes(t, nil)
	_, err := runCmd(t, ShowCmd, "text", testGroupID)
	if err == nil || !strings.HasPrefix(err.Error(), "error getting group: ") {
		t.Errorf("unexpected error %v", err)
	}
}
