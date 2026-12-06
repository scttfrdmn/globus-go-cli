// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

const (
	testIdentityID  = "ae341a98-d274-11e5-b888-dbae3a8ba545"
	testIdentityID2 = "c699d42e-d274-11e5-bf75-1fc5bf53bb24"
	testIdentityID3 = "0e2a9ac6-d275-11e5-a5b6-8fbc2d1c37aa"
	testUsername    = "user@example.org"
	testUsername2   = "other@example.org"
)

// batchRequest records one request received by the mock Groups service.
type batchRequest struct {
	method string
	path   string
	query  url.Values
	auth   string
	body   map[string]interface{}
}

// mockBatchGroups serves getDoc for GET and postDoc for POST requests and
// records every request.
func mockBatchGroups(t *testing.T, getDoc, postDoc string) *[]batchRequest {
	t.Helper()
	var reqs []batchRequest
	useMockGroups(t, func(w http.ResponseWriter, r *http.Request) {
		rec := batchRequest{method: r.Method, path: r.URL.Path, query: r.URL.Query(), auth: r.Header.Get("Authorization")}
		doc := getDoc
		if r.Method == http.MethodPost {
			doc = postDoc
			if err := json.NewDecoder(r.Body).Decode(&rec.body); err != nil {
				t.Errorf("decoding POST body: %v", err)
			}
		}
		reqs = append(reqs, rec)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, doc)
	})
	return &reqs
}

// useMockAuth points getAuthClient at a mock Auth service that knows the
// given username -> identity ID mappings, and records each lookup's query.
func useMockAuth(t *testing.T, identities map[string]string) *[]url.Values {
	t.Helper()
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		found := []map[string]string{}
		username := r.URL.Query().Get("usernames")
		if id, ok := identities[username]; ok {
			found = append(found, map[string]string{"id": id, "username": username})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"identities": found})
	}))
	t.Cleanup(srv.Close)
	orig := getAuthClient
	getAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getAuthClient = orig })
	return &queries
}

// resetFlags restores cmd's flags to their defaults when the test ends, since
// the package-level commands keep flag values between executions.
func resetFlags(t *testing.T, cmd *cobra.Command) {
	t.Helper()
	t.Cleanup(func() {
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		})
	})
}

// memberDoc is a batch-action result record for identity.
func memberDoc(identityID, username string) string {
	return fmt.Sprintf(`{"group_id":%q,"identity_id":%q,"username":%q,"role":"member","status":"active"}`,
		testGroupID, identityID, username)
}

func TestMemberAddPrintsRecord(t *testing.T) {
	reqs := mockBatchGroups(t, "", `{"add":[`+memberDoc(testIdentityID, testUsername)+`]}`)
	resetFlags(t, MemberAddCmd)
	out, err := runCmd(t, MemberAddCmd, "text", testGroupID, testIdentityID, "--role", "manager")
	if err != nil {
		t.Fatal(err)
	}
	want := "Group ID:            " + testGroupID + "\n" +
		"Added User ID:       " + testIdentityID + "\n" +
		"Added User Username: " + testUsername + "\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
	if len(*reqs) != 1 {
		t.Fatalf("expected 1 request, got %d", len(*reqs))
	}
	req := (*reqs)[0]
	if req.method != http.MethodPost || req.path != "/groups/"+testGroupID {
		t.Errorf("unexpected request %s %s", req.method, req.path)
	}
	if req.auth != "Bearer test-token" {
		t.Errorf("unexpected Authorization %q", req.auth)
	}
	wantBody := map[string]interface{}{"add": []interface{}{
		map[string]interface{}{"identity_id": testIdentityID, "role": "manager"},
	}}
	if !reflect.DeepEqual(req.body, wantBody) {
		t.Errorf("body:\n got  %v\n want %v", req.body, wantBody)
	}
}

func TestJoinRequestPrintsRecord(t *testing.T) {
	reqs := mockBatchGroups(t, "", `{"request_join":[`+memberDoc(testIdentityID, testUsername)+`]}`)
	resetFlags(t, JoinCmd)
	out, err := runCmd(t, JoinCmd, "text", testGroupID, "--identity", testIdentityID, "--request")
	if err != nil {
		t.Fatal(err)
	}
	want := "Group ID: " + testGroupID + "\nUser ID:  " + testIdentityID + "\nUsername: " + testUsername + "\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
	if _, ok := (*reqs)[0].body["request_join"]; !ok {
		t.Errorf("expected a request_join action, got %v", (*reqs)[0].body)
	}
}

// TestBatchActionsFailOnErrors covers issue #74: Groups answers a failed
// action with HTTP 200, an empty result list and an errors map, and each
// command must fail rather than report success.
func TestBatchActionsFailOnErrors(t *testing.T) {
	cases := []struct {
		name     string
		cmd      func() *cobra.Command
		args     []string
		action   string
		fallback string
	}{
		{"member add", func() *cobra.Command { return MemberAddCmd }, []string{testGroupID, testIdentityID}, "add", "Could not add user to group"},
		{"member approve", memberApproveCmd, []string{testGroupID, testIdentityID}, "approve", "Could not approve the user to join the group"},
		{"member reject", memberRejectCmd, []string{testGroupID, testIdentityID}, "reject", "Could not reject the user from the group"},
		{"member remove", func() *cobra.Command { return MemberRemoveCmd }, []string{testGroupID, testIdentityID}, "remove", "Could not remove the user from the group"},
		{"member invite", func() *cobra.Command { return MemberInviteCmd }, []string{testGroupID, testIdentityID}, "invite", "Could not invite the user to the group"},
		{"member accept", memberAcceptCmd, []string{testGroupID, testIdentityID}, "accept", "Could not accept invite"},
		{"member decline", memberDeclineCmd, []string{testGroupID, testIdentityID}, "decline", "Could not decline invite"},
		{"invite accept", inviteAcceptCmd, []string{testGroupID, "--identity", testIdentityID}, "accept", "Could not accept invite"},
		{"invite decline", inviteDeclineCmd, []string{testGroupID, "--identity", testIdentityID}, "decline", "Could not decline invite"},
		{"join", func() *cobra.Command { return JoinCmd }, []string{testGroupID, "--identity", testIdentityID}, "join", "Could not join group"},
		{"join --request", func() *cobra.Command { return JoinCmd }, []string{testGroupID, "--identity", testIdentityID, "--request"}, "request_join", "Could not join group"},
		{"leave", func() *cobra.Command { return LeaveCmd }, []string{testGroupID, "--identity", testIdentityID}, "leave", "Could not leave group"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			detail := "Identity " + testIdentityID + " cannot " + tc.action
			for _, format := range []string{"text", "json"} {
				for _, resp := range []struct{ doc, want string }{
					{fmt.Sprintf(`{%q:[],"errors":{%q:[{"code":"INVALID","detail":%q,"identity_id":%q}]}}`,
						tc.action, tc.action, detail, testIdentityID), detail},
					{fmt.Sprintf(`{%q:[]}`, tc.action), tc.fallback},
					{fmt.Sprintf(`{%q:[],"errors":{%q:[]}}`, tc.action, tc.action), tc.fallback},
				} {
					reqs := mockBatchGroups(t, "", resp.doc)
					cmd := tc.cmd()
					resetFlags(t, cmd)
					// Cobra writes the usage text to cmd's out on error;
					// only the command's own output matters here.
					cmd.SilenceUsage = true
					t.Cleanup(func() { cmd.SilenceUsage = false })
					out, err := runCmd(t, cmd, format, tc.args...)
					if err == nil || err.Error() != resp.want {
						t.Errorf("%s, %s: error = %v, want %q", format, resp.doc, err, resp.want)
					}
					if out != "" {
						t.Errorf("%s, %s: expected no output, got %q", format, resp.doc, out)
					}
					if n := len(*reqs); n != 1 || (*reqs)[0].body[tc.action] == nil {
						t.Errorf("%s: expected one %s request, got %+v", format, tc.action, *reqs)
					}
				}
			}
		})
	}
}

func TestBatchActionHTTPError(t *testing.T) {
	useMockGroups(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"code":"FORBIDDEN","detail":"not a manager"}`)
	})
	_, err := runCmd(t, MemberRemoveCmd, "text", testGroupID, testIdentityID)
	if err == nil || !strings.HasPrefix(err.Error(), "error removing member: ") {
		t.Errorf("unexpected error %v", err)
	}
}

func TestBatchActionJSONPrintsFullDocument(t *testing.T) {
	doc := `{"remove":[` + memberDoc(testIdentityID, testUsername) + `],"errors":{"remove":[]}}`
	mockBatchGroups(t, "", doc)
	out, err := runCmd(t, MemberRemoveCmd, "json", testGroupID, testIdentityID)
	if err != nil {
		t.Fatal(err)
	}
	var got, want interface{}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	_ = json.Unmarshal([]byte(doc), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON output:\n got  %v\n want %v", got, want)
	}

	// --jmespath filters the same document.
	orig := output.JMESPathHook
	output.JMESPathHook = func() string { return "remove[0].username" }
	t.Cleanup(func() { output.JMESPathHook = orig })
	out, err = runCmd(t, MemberRemoveCmd, "text", testGroupID, testIdentityID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != `"`+testUsername+`"` {
		t.Errorf("jmespath output %q", out)
	}
}

func TestBatchActionDefaultBaseURL(t *testing.T) {
	var gotURL string
	orig := getBatchConfig
	getBatchConfig = func(context.Context) (*core.Config, error) {
		return &core.Config{AccessToken: "test-token", Scopes: []string{"test"}, HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotURL = r.URL.String()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"approve":[` + memberDoc(testIdentityID, testUsername) + `]}`)),
					Request:    r,
				}, nil
			}),
		}}, nil
	}
	t.Cleanup(func() { getBatchConfig = orig })

	if _, err := runCmd(t, memberApproveCmd(), "text", testGroupID, testIdentityID); err != nil {
		t.Fatal(err)
	}
	if want := "https://groups.api.globus.org/v2/groups/" + testGroupID; gotURL != want {
		t.Errorf("request URL %q, want %q", gotURL, want)
	}
}

// roundTripFunc adapts a function to http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMemberCommandsResolveUsernames(t *testing.T) {
	queries := useMockAuth(t, map[string]string{testUsername: testIdentityID})
	reqs := mockBatchGroups(t, "", `{"invite":[`+memberDoc(testIdentityID, testUsername)+`]}`)
	resetFlags(t, MemberInviteCmd)
	if _, err := runCmd(t, MemberInviteCmd, "text", testGroupID, testUsername, "--provision-identity"); err != nil {
		t.Fatal(err)
	}
	if len(*queries) != 1 || (*queries)[0].Get("usernames") != testUsername || (*queries)[0].Get("provision") != "true" {
		t.Errorf("unexpected identity lookups %v", *queries)
	}
	wantBody := map[string]interface{}{"invite": []interface{}{
		map[string]interface{}{"identity_id": testIdentityID, "role": "member"},
	}}
	if !reflect.DeepEqual((*reqs)[0].body, wantBody) {
		t.Errorf("body:\n got  %v\n want %v", (*reqs)[0].body, wantBody)
	}

	// An identity ID is used as-is (canonicalized), with no Auth lookup.
	*queries = nil
	*reqs = nil
	if _, err := runCmd(t, MemberInviteCmd, "text", testGroupID, strings.ToUpper(testIdentityID)); err != nil {
		t.Fatal(err)
	}
	if len(*queries) != 0 {
		t.Errorf("expected no identity lookup, got %v", *queries)
	}
	if got := (*reqs)[0].body["invite"].([]interface{})[0].(map[string]interface{})["identity_id"]; got != testIdentityID {
		t.Errorf("identity_id = %v, want %s", got, testIdentityID)
	}
}

func TestUnresolvableIdentities(t *testing.T) {
	useMockAuth(t, nil)
	cases := []struct {
		name string
		cmd  *cobra.Command
		args []string
		want string
	}{
		{"unknown username", memberApproveCmd(), []string{testGroupID, "nobody@example.org"},
			"Couldn't determine identity from user value: nobody@example.org"},
		{"unknown --identity", inviteAcceptCmd(), []string{testGroupID, "--identity", "nobody@example.org"},
			"Couldn't determine identity from value: nobody@example.org"},
		{"not an identity", memberRejectCmd(), []string{testGroupID, "not-an-identity"},
			"'not-an-identity' does not appear to be a valid identity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reqs := mockBatchGroups(t, "", `{}`)
			_, err := runCmd(t, tc.cmd, "text", tc.args...)
			if err == nil || err.Error() != tc.want {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
			if len(*reqs) != 0 {
				t.Errorf("expected no Groups request, got %+v", *reqs)
			}
		})
	}
}

func TestInviteAcceptAllInvitations(t *testing.T) {
	group := fmt.Sprintf(`{"id":%q,"name":"g","my_memberships":[
		{"identity_id":%q,"username":%q,"role":"member","status":"invited"},
		{"identity_id":%q,"username":%q,"role":"member","status":"invited"},
		{"identity_id":%q,"username":"third@example.org","role":"member","status":"active"}]}`,
		testGroupID, testIdentityID, testUsername, testIdentityID2, testUsername2, testIdentityID3)
	result := `{"accept":[` + memberDoc(testIdentityID, testUsername) + `,` + memberDoc(testIdentityID2, testUsername2) + `]}`
	reqs := mockBatchGroups(t, group, result)

	out, err := runCmd(t, InviteCmd(), "text", "accept", testGroupID)
	if err != nil {
		t.Fatal(err)
	}
	want := "Accepted invitation as\n" +
		"  " + testIdentityID + " (" + testUsername + ")\n" +
		"  " + testIdentityID2 + " (" + testUsername2 + ")\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
	if len(*reqs) != 2 || (*reqs)[0].method != http.MethodGet || (*reqs)[1].method != http.MethodPost {
		t.Fatalf("expected GET then POST, got %+v", *reqs)
	}
	if got := (*reqs)[0].query.Get("include"); got != "my_memberships" {
		t.Errorf("include = %q, want my_memberships", got)
	}
	wantBody := map[string]interface{}{"accept": []interface{}{
		map[string]interface{}{"identity_id": testIdentityID},
		map[string]interface{}{"identity_id": testIdentityID2},
	}}
	if !reflect.DeepEqual((*reqs)[1].body, wantBody) {
		t.Errorf("body:\n got  %v\n want %v", (*reqs)[1].body, wantBody)
	}
}

func TestInviteDeclineIdentity(t *testing.T) {
	useMockAuth(t, map[string]string{testUsername: testIdentityID})
	reqs := mockBatchGroups(t, "", `{"decline":[`+memberDoc(testIdentityID, testUsername)+`]}`)
	out, err := runCmd(t, inviteDeclineCmd(), "text", testGroupID, "--identity", testUsername)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Declined invitation as " + testIdentityID + " (" + testUsername + ")\n"; out != want {
		t.Errorf("output %q, want %q", out, want)
	}
	if len(*reqs) != 1 || (*reqs)[0].method != http.MethodPost {
		t.Errorf("expected only the POST, got %+v", *reqs)
	}
}

func TestMemberAcceptUsesInviteOutput(t *testing.T) {
	mockBatchGroups(t, "", `{"accept":[`+memberDoc(testIdentityID, testUsername)+`]}`)
	out, err := runCmd(t, memberAcceptCmd(), "text", testGroupID, testIdentityID)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Accepted invitation as " + testIdentityID + " (" + testUsername + ")\n"; out != want {
		t.Errorf("output %q, want %q", out, want)
	}
}

func TestInviteAcceptNoInvitations(t *testing.T) {
	group := fmt.Sprintf(`{"id":%q,"my_memberships":[{"identity_id":%q,"status":"active"}]}`, testGroupID, testIdentityID)
	reqs := mockBatchGroups(t, group, `{}`)
	_, err := runCmd(t, inviteAcceptCmd(), "text", testGroupID)
	if want := "You have no invitations for " + testGroupID; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
	if len(*reqs) != 1 {
		t.Errorf("expected only the GET, got %+v", *reqs)
	}
}

func TestLeavePartialSuccess(t *testing.T) {
	doc := `{"leave":[` + memberDoc(testIdentityID, testUsername) + `],"errors":{"leave":[
		{"code":"LAST_ADMIN","detail":"Cannot remove last admin","identity_id":"` + testIdentityID2 + `"},
		{"code":"UNKNOWN"}]}}`
	mockBatchGroups(t, "", doc)
	resetFlags(t, LeaveCmd)
	out, err := runCmd(t, LeaveCmd, "text", testGroupID, "--identity", testIdentityID)
	if err != nil {
		t.Fatal(err)
	}
	want := "Encountered errors leaving group, partial success\n" +
		"  error: Cannot remove last admin (" + testIdentityID2 + ")\n" +
		"  error: <<no detail>>\n" +
		"\n" +
		"Left group as " + testIdentityID + " (" + testUsername + ")\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
}

// useMockUserInfo points getAuthClient at a mock Auth service whose userinfo
// reports sub, and records each request path.
func useMockUserInfo(t *testing.T, sub string) *[]string {
	t.Helper()
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"sub": sub, "preferred_username": testUsername})
	}))
	t.Cleanup(srv.Close)
	orig := getAuthClient
	getAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getAuthClient = orig })
	return &paths
}

func TestJoinDefaultsToCurrentIdentity(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		action string
	}{
		{[]string{testGroupID}, "join"},
		{[]string{testGroupID, "--request"}, "request_join"},
	} {
		authPaths := useMockUserInfo(t, testIdentityID)
		reqs := mockBatchGroups(t, "", `{"`+tc.action+`":[`+memberDoc(testIdentityID, testUsername)+`]}`)
		resetFlags(t, JoinCmd)
		out, err := runCmd(t, JoinCmd, "text", tc.args...)
		if err != nil {
			t.Fatal(err)
		}
		want := "Group ID: " + testGroupID + "\nUser ID:  " + testIdentityID + "\nUsername: " + testUsername + "\n"
		if out != want {
			t.Errorf("%v output:\n got  %q\n want %q", tc.args, out, want)
		}
		if len(*authPaths) != 1 || !strings.HasSuffix((*authPaths)[0], "/oauth2/userinfo") {
			t.Errorf("%v: expected one userinfo request, got %v", tc.args, *authPaths)
		}
		wantBody := map[string]interface{}{tc.action: []interface{}{
			map[string]interface{}{"identity_id": testIdentityID},
		}}
		if len(*reqs) != 1 || !reflect.DeepEqual((*reqs)[0].body, wantBody) {
			t.Errorf("%v: requests %+v, want one POST of %v", tc.args, *reqs, wantBody)
		}
	}
}

func TestJoinIdentitySkipsUserInfo(t *testing.T) {
	authPaths := useMockUserInfo(t, testIdentityID2)
	reqs := mockBatchGroups(t, "", `{"join":[`+memberDoc(testIdentityID, testUsername)+`]}`)
	resetFlags(t, JoinCmd)
	if _, err := runCmd(t, JoinCmd, "text", testGroupID, "--identity", testIdentityID); err != nil {
		t.Fatal(err)
	}
	if len(*authPaths) != 0 {
		t.Errorf("expected no Auth request, got %v", *authPaths)
	}
	if got := (*reqs)[0].body["join"].([]interface{})[0].(map[string]interface{})["identity_id"]; got != testIdentityID {
		t.Errorf("identity_id = %v, want %s", got, testIdentityID)
	}
}

func TestLeaveAllActiveMemberships(t *testing.T) {
	group := fmt.Sprintf(`{"id":%q,"name":"g","my_memberships":[
		{"identity_id":%q,"username":%q,"role":"member","status":"active"},
		{"identity_id":%q,"username":%q,"role":"admin","status":"active"},
		{"identity_id":%q,"username":"third@example.org","role":"member","status":"invited"}]}`,
		testGroupID, testIdentityID, testUsername, testIdentityID2, testUsername2, testIdentityID3)
	result := `{"leave":[` + memberDoc(testIdentityID, testUsername) + `,` + memberDoc(testIdentityID2, testUsername2) + `]}`
	reqs := mockBatchGroups(t, group, result)
	resetFlags(t, LeaveCmd)

	out, err := runCmd(t, LeaveCmd, "text", testGroupID)
	if err != nil {
		t.Fatal(err)
	}
	want := "Left group as\n" +
		"  " + testIdentityID + " (" + testUsername + ")\n" +
		"  " + testIdentityID2 + " (" + testUsername2 + ")\n"
	if out != want {
		t.Errorf("output:\n got  %q\n want %q", out, want)
	}
	if len(*reqs) != 2 || (*reqs)[0].method != http.MethodGet || (*reqs)[1].method != http.MethodPost {
		t.Fatalf("expected GET then POST, got %+v", *reqs)
	}
	if got := (*reqs)[0].query.Get("include"); got != "my_memberships" {
		t.Errorf("include = %q, want my_memberships", got)
	}
	wantBody := map[string]interface{}{"leave": []interface{}{
		map[string]interface{}{"identity_id": testIdentityID},
		map[string]interface{}{"identity_id": testIdentityID2},
	}}
	if !reflect.DeepEqual((*reqs)[1].body, wantBody) {
		t.Errorf("body:\n got  %v\n want %v", (*reqs)[1].body, wantBody)
	}
}

func TestLeaveNoMemberships(t *testing.T) {
	group := fmt.Sprintf(`{"id":%q,"my_memberships":[{"identity_id":%q,"status":"invited"}]}`, testGroupID, testIdentityID)
	reqs := mockBatchGroups(t, group, `{}`)
	resetFlags(t, LeaveCmd)
	_, err := runCmd(t, LeaveCmd, "text", testGroupID)
	if want := "You have no memberships in " + testGroupID; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
	if len(*reqs) != 1 {
		t.Errorf("expected only the GET, got %+v", *reqs)
	}
}
