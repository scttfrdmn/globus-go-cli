// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

const (
	// injectPolicyID is the authentication policy policyRequiredGARE
	// requires.
	injectPolicyID = "6f2c1d7e-3b4a-4a5e-9f0f-8f2a1b7c4d9e"

	// policyRequiredGARE is a Flows error that is a GARE for an
	// authentication policy, globus-sdk-python's get_web_input
	// AUTH_POLICY_REQUIRED_RESPONSE without its web_input_summary.
	policyRequiredGARE = `{"error": {"code": "AUTHENTICATION_POLICY_REQUIRED",
	    "detail": "None of the identities in session meet the requirements for the authentication policy associated with this Web Input's flow."},
	  "code": "AuthenticationPolicyRequired",
	  "authorization_parameters": {"session_required_policies": ["` + injectPolicyID + `"],
	    "session_message": "Globus Flows detected an unsatisfied session policy for this web input."}}`

	// injectedPolicyOutput is what the Python CLI prints (on stdout, exit
	// status 4) for policyRequiredGARE from a request about the
	// TWO_HOP_TRANSFER flow or one of its runs: FlowScopeInjector adds the
	// flow's user scope, which the session update requests too, and the
	// message is the default (the error's message is "").
	injectedPolicyOutput = errhooks.DefaultSessionReauthMessage + "\n\n" +
		"Please run:\n\n" +
		"    globus session update --policy '" + injectPolicyID + "' --scope '" + resumeFlowScope + "'\n\n" +
		"to re-authenticate with the required identities.\n"

	// upperFlowID and upperRunID are the TWO_HOP_TRANSFER flow and run IDs
	// as a user might type them, which the commands use in canonical form.
	upperFlowID = "24BC4997-B483-4C25-A19C-64B0AFC00743"
	upperRunID  = "{36AD9F9AAD29488FBEB4C22AB729643A}"
)

// mockResponse is a mock Flows response: an HTTP status and JSON document.
type mockResponse struct {
	status int
	doc    string
}

// useMockFlowsResponses points the Flows requests at a mock that answers
// each "METHOD /path" of routes with its response, and the Auth client at
// a mock that knows recordIdentities. It returns the Flows requests.
func useMockFlowsResponses(t *testing.T, routes map[string]mockResponse) *[]recordedRequest {
	t.Helper()
	var mu sync.Mutex
	var reqs []recordedRequest
	useMockFlows(t, func(w http.ResponseWriter, r *http.Request) {
		req := recordedRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, auth: r.Header.Get("Authorization")}
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		resp, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected Flows request %s", req)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.status)
		_, _ = io.WriteString(w, resp.doc)
	})
	useMockResumeAuth(t, "")
	return &reqs
}

// searchRequest is a request the mock Search service received.
type searchRequest struct {
	method, path, auth string
	body               interface{}
}

// useMockSearch points the Search lookup of a run's flow at a mock that
// answers every request with status and doc, authorized with
// "search-token". It returns the requests.
func useMockSearch(t *testing.T, status int, doc string) *[]searchRequest {
	t.Helper()
	var mu sync.Mutex
	var reqs []searchRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := searchRequest{method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization")}
		if err := json.NewDecoder(r.Body).Decode(&req.body); err != nil {
			t.Errorf("Search request body: %v", err)
		}
		mu.Lock()
		reqs = append(reqs, req)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, doc)
	}))
	t.Cleanup(srv.Close)
	orig := getSearchConfig
	getSearchConfig = func(context.Context) (*core.Config, error) {
		return &core.Config{BaseURL: srv.URL, AccessToken: "search-token", Scopes: []string{"test"}}, nil
	}
	t.Cleanup(func() { getSearchConfig = orig })
	return &reqs
}

// runSearchResult is a Search result for the run index with one entry,
// for the run runID of the flow flowID.
func runSearchResultDoc(runID, flowID string) string {
	return `{"@datatype": "GSearchResult", "@version": "2017-09-01", "count": 1, "has_next_page": false, "offset": 0, "total": 1,
	  "gmeta": [{"@datatype": "GMetaResult", "@version": "2019-08-27", "subject": "` + runID + `",
	    "entries": [{"entry_id": null, "content": {"run_id": "` + runID + `", "flow_id": "` + flowID + `"}}]}]}`
}

// wantRunSearch is the Search request the Python CLI's FlowIdResolver
// sends for the run runID.
func wantRunSearch(runID string) searchRequest {
	return searchRequest{
		method: http.MethodPost,
		path:   "/v1/index/2a318659-a547-4b48-a0fc-e0c19081a960/search",
		auth:   "Bearer search-token",
		body: map[string]interface{}{
			"filters": []interface{}{map[string]interface{}{
				"type": "match_any", "field_name": "run_id", "values": []interface{}{runID},
			}},
			"limit": float64(1),
		},
	}
}

// hookedResult is what a command printed, the exit status its error asks
// for as the CLI reports it, and the error RunE returned.
type hookedResult struct {
	stdout, stderr string
	status         int
	err            error
}

// runHooked runs cmd with args in format, reporting its error through the
// error hooks as the CLI does (with no cobra usage or "Error:" line).
func runHooked(t *testing.T, cmd *cobra.Command, format string, args ...string) hookedResult {
	t.Helper()
	viper.Set("format", format)
	silenceUsage, silenceErrors := cmd.SilenceUsage, cmd.SilenceErrors
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	t.Cleanup(func() {
		viper.Set("format", "")
		cmd.SilenceUsage, cmd.SilenceErrors = silenceUsage, silenceErrors
	})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	r := hookedResult{err: err}
	if reported := errhooks.Handle(cmd, err); reported != nil {
		r.status = 1
		var status *output.ExitStatusError
		if errors.As(reported, &status) {
			r.status = status.Status
		}
	}
	r.stdout, r.stderr = out.String(), errOut.String()
	return r
}

// TestFlowScopeInjection checks the eleven commands that the Python CLI
// wraps in a FlowScopeInjector: an auth requirements error from the
// request suggests the "globus session" command with the flow's own scope
// added. A flow command knows its flow; a run command looks the run's flow
// up in Search, except resume once it has the run. IDs are used in
// canonical form, as click.UUID gives them.
func TestFlowScopeInjection(t *testing.T) {
	var (
		flowPath = "/flows/" + twoHopFlowID
		runPath  = "/runs/" + twoHopRunID
		gare     = mockResponse{http.StatusForbidden, policyRequiredGARE}
		run      = mockResponse{http.StatusOK, twoHopRunDoc}
		logs     = mockResponse{http.StatusOK, runLogsFixture}
	)
	for _, tc := range []struct {
		name   string
		cmd    *cobra.Command
		args   []string
		routes map[string]mockResponse
		// searched is whether the run's flow is looked up.
		searched bool
		// suffix is whether the output ends with the suggestion, after
		// what the command printed before the failure.
		suffix bool
	}{
		{name: "flows show", cmd: ShowCmd, args: []string{upperFlowID},
			routes: map[string]mockResponse{"GET " + flowPath: gare}},
		{name: "flows delete", cmd: DeleteCmd, args: []string{upperFlowID, "--yes"},
			routes: map[string]mockResponse{"DELETE " + flowPath: gare}},
		{name: "flows update", cmd: UpdateCmd, args: []string{upperFlowID, "--subtitle", "s"},
			routes: map[string]mockResponse{"PUT " + flowPath: gare}},
		{name: "flows start", cmd: StartCmd, args: []string{upperFlowID, "--input", "{}"},
			routes: map[string]mockResponse{"POST " + flowPath + "/run": gare}},
		{name: "flows run show", cmd: RunShowCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"GET " + runPath: gare}, searched: true},
		{name: "flows run show-definition", cmd: RunShowDefinitionCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"GET " + runPath + "/definition": gare}, searched: true},
		{name: "flows run update", cmd: RunUpdateCmd, args: []string{upperRunID, "--label", "l"},
			routes: map[string]mockResponse{"PUT " + runPath: gare}, searched: true},
		{name: "flows run cancel", cmd: RunCancelCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"POST " + runPath + "/cancel": gare}, searched: true},
		{name: "flows run delete", cmd: RunDeleteCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"POST " + runPath + "/release": gare}, searched: true},
		{name: "flows run show-logs, the log", cmd: RunShowLogsCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"GET " + runPath + "/log": gare}, searched: true},
		{name: "flows run show-logs, the run", cmd: RunShowLogsCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"GET " + runPath + "/log": logs, "GET " + runPath: gare}, searched: true, suffix: true},
		{name: "flows run resume, the run", cmd: RunResumeCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"GET " + runPath: gare}, searched: true},
		// Resuming, the flow is the run's.
		{name: "flows run resume, the resume", cmd: RunResumeCmd, args: []string{upperRunID},
			routes: map[string]mockResponse{"GET " + runPath: run, "POST " + runPath + "/resume": gare}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetFlowsFlags(t)
			flowReqs := useMockFlowsResponses(t, tc.routes)
			searches := useMockSearch(t, http.StatusOK, runSearchResultDoc(twoHopRunID, twoHopFlowID))
			r := runHooked(t, tc.cmd, "text", tc.args...)
			if tc.suffix && !strings.HasSuffix(r.stdout, "\n"+injectedPolicyOutput) || !tc.suffix && r.stdout != injectedPolicyOutput {
				t.Errorf("output:\n%s\nwant:\n%s", r.stdout, injectedPolicyOutput)
			}
			if r.status != 4 {
				t.Errorf("exit status %d, want 4", r.status)
			}
			var authReqs *errhooks.AuthRequirementsError
			if !errors.As(r.err, &authReqs) || authReqs.Origin == nil {
				t.Errorf("err = %v, want an AuthRequirementsError with its origin", r.err)
			}
			for _, req := range *flowReqs {
				if _, ok := tc.routes[req.method+" "+req.path]; !ok {
					t.Errorf("request %s is not for the canonical ID", req)
				}
			}
			var want []searchRequest
			if tc.searched {
				want = []searchRequest{wantRunSearch(twoHopRunID)}
			}
			if !reflect.DeepEqual(*searches, want) {
				t.Errorf("Search requests %+v, want %+v", *searches, want)
			}
		})
	}
}

// TestFlowScopeInjectionScopes checks the scopes the suggested consent
// command requests: the flow's scope first, unless a required scope
// already starts with it.
func TestFlowScopeInjectionScopes(t *testing.T) {
	const transferAll = "urn:globus:auth:scope:transfer.api.globus.org:all"
	consent := func(scopes ...string) string {
		quoted := make([]string, len(scopes))
		for i, s := range scopes {
			quoted[i] = "'" + s + "'"
		}
		return errhooks.DefaultConsentReauthMessage + "\n\nPlease run:\n\n" +
			"  globus session consent " + strings.Join(quoted, " ") + "\n\nto login with the required scopes.\n"
	}
	for _, tc := range []struct {
		name, doc, want string
	}{
		{"added first", `{"code": "ConsentRequired", "message": "m", "required_scopes": ["` + transferAll + `"]}`,
			consent(resumeFlowScope, transferAll)},
		{"already there", `{"code": "ConsentRequired", "message": "m", "required_scopes": ["` + transferAll + `", "` + resumeFlowScope + `"]}`,
			consent(transferAll, resumeFlowScope)},
		{"already there, with dependencies", `{"code": "ConsentRequired", "message": "m", "required_scopes": ["` + resumeRequiredScope + `"]}`,
			consent(resumeRequiredScope)},
		// Session requirements other than identities, domains or policies
		// print nothing, until the flow's scope is required.
		{"no scopes", `{"code": "AuthorizationRequired", "authorization_parameters": {"session_required_mfa": true}}`,
			consent(resumeFlowScope)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useMockFlowsResponses(t, map[string]mockResponse{"GET /flows/" + twoHopFlowID: {http.StatusForbidden, tc.doc}})
			r := runHooked(t, ShowCmd, "text", twoHopFlowID)
			if r.stdout != tc.want || r.status != 4 {
				t.Errorf("exit %d, output:\n%s\nwant:\n%s", r.status, r.stdout, tc.want)
			}
		})
	}
}

// TestFlowScopeInjectionLeavesOtherErrors checks the errors returned as
// they are: one that is not a GARE (whose run is not looked up), and, for
// a run, a GARE whose flow the Search lookup cannot find.
func TestFlowScopeInjectionLeavesOtherErrors(t *testing.T) {
	notFound := mockResponse{http.StatusNotFound, `{"error": {"code": "NOT_FOUND", "detail": "No run found"}}`}
	gare := mockResponse{http.StatusForbidden, policyRequiredGARE}
	for _, tc := range []struct {
		name     string
		flows    mockResponse
		search   *mockResponse // nil: no Search login
		searched bool
	}{
		{name: "not a GARE", flows: notFound, search: &mockResponse{http.StatusOK, runSearchResultDoc(twoHopRunID, twoHopFlowID)}},
		{name: "no Search login", flows: gare},
		{name: "Search error", flows: gare, search: &mockResponse{http.StatusForbidden, `{"code": "Forbidden.Generic", "message": "no", "status": 403}`}, searched: true},
		{name: "no result", flows: gare, search: &mockResponse{http.StatusOK, `{"gmeta": [], "total": 0}`}, searched: true},
		{name: "no entry", flows: gare, search: &mockResponse{http.StatusOK, `{"gmeta": [{"subject": "s", "entries": []}]}`}, searched: true},
		{name: "no flow_id", flows: gare, search: &mockResponse{http.StatusOK, `{"gmeta": [{"entries": [{"content": {"run_id": "r"}}]}]}`}, searched: true},
		{name: "flow_id not a UUID", flows: gare, search: &mockResponse{http.StatusOK, runSearchResultDoc(twoHopRunID, "not-a-uuid")}, searched: true},
		{name: "not a Search result", flows: gare, search: &mockResponse{http.StatusOK, `{"gmeta": "x"}`}, searched: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useMockFlowsResponses(t, map[string]mockResponse{"GET /runs/" + twoHopRunID: tc.flows})
			searches := &[]searchRequest{}
			if tc.search != nil {
				searches = useMockSearch(t, tc.search.status, tc.search.doc)
			}
			r := runHooked(t, RunShowCmd, "text", twoHopRunID)
			var authReqs *errhooks.AuthRequirementsError
			var apiErr *core.APIError
			if errors.As(r.err, &authReqs) || !errors.As(r.err, &apiErr) {
				t.Errorf("err = %#v, want the API error", r.err)
			}
			if strings.Contains(r.stdout+r.stderr, resumeFlowScope) {
				t.Errorf("the flow's scope was suggested:\n%s%s", r.stdout, r.stderr)
			}
			if got := len(*searches) > 0; got != tc.searched {
				t.Errorf("searched %v, want %v", got, tc.searched)
			}
		})
	}
}

// TestFlowScopeInjectionJSON checks -F json prints the error's document
// as returned, as the Python CLI's json_error_handler does for the
// injector's origin, with exit status 1.
func TestFlowScopeInjectionJSON(t *testing.T) {
	useMockFlowsResponses(t, map[string]mockResponse{"GET /flows/" + twoHopFlowID: {http.StatusForbidden, policyRequiredGARE}})
	r := runHooked(t, ShowCmd, "json", twoHopFlowID)
	want, err := output.DumpPython([]byte(policyRequiredGARE), output.PyDumpOptions{Indent: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.stdout != "" || r.stderr != string(want)+"\n" || r.status != 1 {
		t.Errorf("exit %d, stdout %q, stderr:\n%s\nwant:\n%s", r.status, r.stdout, r.stderr, want)
	}
}

// TestStartAndResumeUseFlowToken checks start and resume send their
// request with the token for the flow's own scope, as the Python CLI's
// SpecificFlowClient does, and the commands' other requests with the
// Flows token: resume's GET of the run, and start --wait's polling.
func TestStartAndResumeUseFlowToken(t *testing.T) {
	resetFlowsFlags(t)
	origInterval := startPollInterval
	startPollInterval = time.Millisecond
	t.Cleanup(func() { startPollInterval = origInterval })
	flowReqs, _ := useMockRecordServices(t, map[string]string{
		"POST /flows/" + twoHopFlowID + "/run":  twoHopRunDoc,
		"GET /runs/" + twoHopRunID:              runDeleteDoc,
		"POST /runs/" + twoHopRunID + "/resume": twoHopRunDoc,
	})
	flow, general := "Bearer "+flowToken(twoHopFlowID), "Bearer test-token"
	for _, tc := range []struct {
		name string
		cmd  *cobra.Command
		args []string
		want []string // "REQUEST AUTHORIZATION"
	}{
		{"start", StartCmd, []string{upperFlowID, "--input", "{}"},
			[]string{"POST /flows/" + twoHopFlowID + "/run " + flow}},
		{"start --wait", StartCmd, []string{twoHopFlowID, "--input", "{}", "--wait"},
			[]string{"POST /flows/" + twoHopFlowID + "/run " + flow, "GET /runs/" + twoHopRunID + " " + general}},
		{"run resume", RunResumeCmd, []string{upperRunID},
			[]string{"GET /runs/" + twoHopRunID + " " + general, "POST /runs/" + twoHopRunID + "/resume " + flow}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*flowReqs = nil
			if _, err := runCmd(t, tc.cmd, "json", tc.args...); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range *flowReqs {
				got = append(got, r.String()+" "+r.auth)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("requests\n got  %q\n want %q", got, tc.want)
			}
		})
	}
}

// useStoredFlowLogins points getFlowConfig at the production
// specificFlowConfig, reading a new token storage, with requests going to
// the mock Flows service of useMockFlows (which must be set up first). It
// stores a login token for each of flowIDs' scopes.
func useStoredFlowLogins(t *testing.T, flowIDs ...string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	t.Setenv("GLOBUS_CLIENT_ID", "")
	t.Setenv("GLOBUS_CLIENT_SECRET", "")
	origProfile := viper.GetString("profile")
	viper.Set("profile", "")
	t.Cleanup(func() { viper.Set("profile", origProfile) })
	for _, id := range flowIDs {
		if err := globusauth.StoreTokens("", time.Now(), globusauth.StoredToken{ResourceServer: id,
			AccessToken: "at-login-" + id, Scope: globusauth.FlowScope(id), ExpiresIn: 3600, TokenType: "Bearer"}); err != nil {
			t.Fatal(err)
		}
	}
	mock := getFlowConfig
	getFlowConfig = func(ctx context.Context, flowID string) (*core.Config, error) {
		cfg, err := specificFlowConfig(ctx, flowID)
		if err != nil {
			return nil, err
		}
		m, err := mock(ctx, flowID)
		if err != nil {
			return nil, err
		}
		cfg.BaseURL = m.BaseURL
		return cfg, nil
	}
}

// TestFlowLogin checks start and resume read the flow's token where
// `globus login --flow FLOW_ID` stores it, and without it fail with the
// MissingLoginError of Python's get_specific_flow_client (on stderr, exit
// status 4), before the request: for resume, after it gets the run, whose
// flow the command names, and before it checks the run's inactive reason.
func TestFlowLogin(t *testing.T) {
	const otherFlowID = "1a3b5c7e-0000-4000-8000-0000000000f1"
	missing := func(flowID string) string {
		return "MissingLoginError: Missing 'user' consent for a flow.\nPlease run:\n\n  globus login --flow " + flowID + "\n\n"
	}
	inactive := inactiveRun(t, consentRequiredDetails)
	for _, tc := range []struct {
		name    string
		cmd     *cobra.Command
		args    []string
		logins  []string
		stderr  string
		status  int
		reqs    []string // "REQUEST AUTHORIZATION"
		consent bool     // whether the user's consents are looked up
	}{
		{name: "start, no login", cmd: StartCmd, args: []string{upperFlowID, "--input", "{}"},
			logins: []string{otherFlowID}, stderr: missing(twoHopFlowID), status: 4},
		{name: "start", cmd: StartCmd, args: []string{upperFlowID, "--input", "{}"}, logins: []string{twoHopFlowID},
			reqs: []string{"POST /flows/" + twoHopFlowID + "/run Bearer at-login-" + twoHopFlowID}},
		{name: "resume, no login", cmd: RunResumeCmd, args: []string{twoHopRunID}, logins: []string{otherFlowID},
			stderr: missing(twoHopFlowID), status: 4, reqs: []string{"GET /runs/" + twoHopRunID + " Bearer test-token"}},
		{name: "resume", cmd: RunResumeCmd, args: []string{twoHopRunID}, logins: []string{twoHopFlowID}, consent: true,
			reqs: []string{"GET /runs/" + twoHopRunID + " Bearer test-token", "POST /runs/" + twoHopRunID + "/resume Bearer at-login-" + twoHopFlowID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetFlowsFlags(t)
			flowReqs, _ := useMockRecordServices(t, map[string]string{
				"POST /flows/" + twoHopFlowID + "/run":  twoHopRunDoc,
				"GET /runs/" + twoHopRunID:              inactive,
				"POST /runs/" + twoHopRunID + "/resume": twoHopRunDoc,
			})
			consents := ""
			if tc.consent {
				consents = consentsPresent
			}
			useMockResumeAuth(t, consents)
			useStoredFlowLogins(t, tc.logins...)
			r := runHooked(t, tc.cmd, "json", tc.args...)
			if r.stderr != tc.stderr || r.status != tc.status {
				t.Errorf("exit %d, stderr\n got  %q\n want %q", r.status, r.stderr, tc.stderr)
			}
			var got []string
			for _, req := range *flowReqs {
				got = append(got, req.String()+" "+req.auth)
			}
			if !reflect.DeepEqual(got, tc.reqs) {
				t.Errorf("requests\n got  %q\n want %q", got, tc.reqs)
			}
		})
	}
}

// TestRunResumeEpilogCanonicalRunID checks the resume epilog names the run
// as click.UUID gives it: lowercase and hyphenated.
func TestRunResumeEpilogCanonicalRunID(t *testing.T) {
	resetFlowsFlags(t)
	flowReqs, _ := useMockRecordServices(t, map[string]string{"GET /runs/" + twoHopRunID: inactiveRun(t, sessionRequiredDetails)})
	useMockResumeAuth(t, "")
	out, status := runResume(t, "text", upperRunID)
	if out != sessionRequiredOutput || status != 4 {
		t.Errorf("exit %d, output:\n%s\nwant:\n%s", status, out, sessionRequiredOutput)
	}
	if got, want := joinRequests(*flowReqs), "GET /runs/"+twoHopRunID; got != want {
		t.Errorf("Flows requests %s, want %s", got, want)
	}
}

// TestRunResumeRunWithoutFlow checks resume fails, resuming nothing, for a
// run document without a flow ID.
func TestRunResumeRunWithoutFlow(t *testing.T) {
	resetFlowsFlags(t)
	flowReqs, _ := useMockRecordServices(t, map[string]string{"GET /runs/" + twoHopRunID: `{"run_id": "` + twoHopRunID + `", "status": "ACTIVE"}`})
	_, err := runCmd(t, RunResumeCmd, "text", twoHopRunID)
	if err == nil || !strings.Contains(err.Error(), "flow_id") {
		t.Errorf("err = %v, want one naming flow_id", err)
	}
	if len(*flowReqs) != 1 {
		t.Errorf("Flows requests %v, want the GET only", *flowReqs)
	}
}

func TestUUIDArg(t *testing.T) {
	const id = "36ad9f9a-ad29-488f-beb4-c22ab729643a"
	for _, tc := range []struct{ arg, want string }{
		{id, id},
		{strings.ToUpper(id), id},
		{"36AD9F9AAD29488FBEB4C22AB729643A", id},
		{"{" + id + "}", id},
		{"urn:uuid:" + id, id},
		{"  " + id + "\n", id},
		// Not UUIDs: left as given, for the service to reject.
		{"f1", "f1"},
		{"not-a-uuid", "not-a-uuid"},
		{"36ad9f9a-ad29-488f-beb4-c22ab729643g", "36ad9f9a-ad29-488f-beb4-c22ab729643g"},
		{" x ", " x "},
	} {
		if got := uuidArg(tc.arg); got != tc.want {
			t.Errorf("uuidArg(%q) = %q, want %q", tc.arg, got, tc.want)
		}
	}
}
