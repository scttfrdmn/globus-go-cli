// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

const (
	// resumeUserID is the user of the mock Auth, the identity of the
	// globus-sdk auth.get_consents fixture.
	resumeUserID = "8ca28797-3541-4a5d-a264-05b00f91e608"

	// The scopes of the Python CLI's flows run resume tests: the flow's
	// user scope, which depends on Transfer, which depends (optionally) on
	// a collection's data_access.
	resumeFlowScope     = "https://auth.globus.org/scopes/" + twoHopFlowID + "/flow_24bc4997_b483_4c25_a19c_64b0afc00743_user"
	resumeTransferAll   = "urn:globus:auth:scope:transfer.api.globus.org:all"
	resumeDataAccess    = "https://auth.globus.org/scopes/542a86fc-1766-450d-841f-065488a2ec01/data_access"
	resumeRequiredScope = resumeFlowScope + "[" + resumeTransferAll + "[*" + resumeDataAccess + "]]"

	// consentRequiredDetails are the details of a run that is inactive for a
	// missing consent (a legacy action provider ConsentRequired error), as in
	// the Python CLI's tests.
	consentRequiredDetails = `{"code": "ConsentRequired", "description": "Go to Tosche Station to pick up some power converters.",
	  "required_scope": "` + resumeRequiredScope + `", "state_name": "GetPermissionFromUncleOwen",
	  "action_statuses": [{"action_id": "b7ce2daf-1ab9-4a7e-8f1a-1d8f2e3a4b5c", "creator_id": "urn:globus:auth:identity:b44bddda-d274-11e5-978a-9f15789a8150",
	    "details": {"code": "ConsentRequired", "description": "Missing required data_access consent",
	      "required_scope": "` + resumeTransferAll + `[*` + resumeDataAccess + `]", "resolution_url": null},
	    "display_status": "INACTIVE", "state_name": "Transfer", "status": "INACTIVE"}]}`

	// sessionRequiredDetails are the details of a run that is inactive for
	// a session requirement (a GARE), as in the Python CLI's tests.
	sessionRequiredDetails = `{"code": "AuthorizationParameters", "description": "Required identity: shrek (fairytale)",
	  "authorization_parameters": {"session_message": "Required identity: shrek (fairytale)", "session_required_identities": ["shrek@fairytale"]},
	  "state_name": "authn"}`

	// consentsMissing are the user's consents when the run's required scope
	// is not met: the flow scope alone. consentsPresent add the dependent
	// Transfer and data_access consents. Their fields are those of the
	// globus-sdk auth.get_consents fixture.
	consentsMissing = `{"consents": [` + consentFlow + `]}`
	consentsPresent = `{"consents": [` + consentFlow + `, ` + consentTransfer + `, ` + consentDataAccess + `]}`
	consentFlow     = `{"created": "2024-03-18T17:32:51.496893+00:00", "id": 100, "status": "approved", "updated": "2024-03-18T17:32:51.496893+00:00",
	  "allows_refresh": true, "dependency_path": [100], "scope_name": "` + resumeFlowScope + `", "atomically_revocable": false,
	  "effective_identity": "` + resumeUserID + `", "auto_approved": false, "last_used": "2024-03-18T17:34:04.719126+00:00",
	  "scope": "89ecabba-4acf-4e2e-a98d-ce592ccc2818", "client": "065db752-2f43-4fe1-a633-2ee68c9da889"}`
	consentTransfer = `{"created": "2024-03-18T17:32:51.496893+00:00", "id": 101, "status": "approved", "updated": "2024-03-18T17:32:51.496893+00:00",
	  "allows_refresh": true, "dependency_path": [100, 101], "scope_name": "` + resumeTransferAll + `", "atomically_revocable": false,
	  "effective_identity": "` + resumeUserID + `", "auto_approved": false, "last_used": "2024-03-18T17:34:04.719126+00:00",
	  "scope": "89ecabba-4acf-4e2e-a98d-ce592ccc2819", "client": "24bc4997-b483-4c25-a19c-64b0afc00743"}`
	consentDataAccess = `{"created": "2024-03-18T17:32:51.496893+00:00", "id": 102, "status": "approved", "updated": "2024-03-18T17:32:51.496893+00:00",
	  "allows_refresh": true, "dependency_path": [100, 101, 102], "scope_name": "` + resumeDataAccess + `", "atomically_revocable": true,
	  "effective_identity": "` + resumeUserID + `", "auto_approved": false, "last_used": "2024-03-18T17:33:05.178254+00:00",
	  "scope": "fe334c19-4fe6-4d03-ac73-8992beb231b6", "client": "2fbdda78-a599-4cb5-ac3d-1fbcfbc6a754"}`

	// consentMissingOutput and sessionRequiredOutput are what the Python
	// CLI prints (on stdout) when the check fails, exiting with status 4.
	consentMissingOutput = "This run is missing a necessary consent in order to resume.\n\n" +
		"Please run:\n\n" +
		"  globus session consent '" + resumeRequiredScope + "'\n\n" +
		"to login with the required scopes.\n"
	sessionRequiredOutput = "This run has additional authentication requirements that must be met in order to resume.\n\n" +
		"Please run:\n\n" +
		"    globus session update shrek@fairytale\n\n" +
		"to re-authenticate with the required identities.\n\n" +
		"* * *\n\n" +
		"After updating your session, resume the run with\n\n" +
		"    globus flows run resume --skip-inactive-reason-check " + twoHopRunID + "\n\n"
)

// inactiveRun returns globus-sdk's TWO_HOP_TRANSFER_RUN as an INACTIVE run
// with details.
func inactiveRun(t *testing.T, details string) string {
	t.Helper()
	var run map[string]interface{}
	if err := json.Unmarshal([]byte(twoHopRunDoc), &run); err != nil {
		t.Fatal(err)
	}
	run["status"], run["display_status"] = "INACTIVE", "INACTIVE"
	run["details"] = json.RawMessage(details)
	b, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// useMockResumeAuth points the Auth client at a mock whose user is
// resumeUserID with the consents document consents ("" for none expected),
// and which knows recordIdentities for the record's username lookups. It
// returns the "METHOD /path" of each Auth request.
func useMockResumeAuth(t *testing.T, consents string) *[]string {
	t.Helper()
	var mu sync.Mutex
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/identities":
			var docs []string
			for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
				if name, ok := recordIdentities[id]; ok {
					docs = append(docs, fmt.Sprintf(`{"id": %q, "username": %q, "status": "used"}`, id, name))
				}
			}
			_, _ = io.WriteString(w, `{"identities": [`+strings.Join(docs, ", ")+`]}`)
		case "/oauth2/userinfo":
			_, _ = fmt.Fprintf(w, `{"sub": %q, "preferred_username": "shrek@fairytale"}`, resumeUserID)
		case "/api/identities/" + resumeUserID + "/consents":
			if consents == "" {
				t.Errorf("unexpected consents lookup")
			}
			_, _ = io.WriteString(w, consents)
		default:
			t.Errorf("unexpected Auth request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	orig := getAuthClient
	getAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getAuthClient = orig })
	return &reqs
}

// runResume runs flows run resume with args in format, reporting an error
// through the root error hooks (with no usage message) as the CLI does. It
// returns stdout and the exit status.
func runResume(t *testing.T, format string, args ...string) (string, int) {
	t.Helper()
	viper.Set("format", format)
	RunResumeCmd.SilenceUsage = true
	t.Cleanup(func() {
		viper.Set("format", "")
		RunResumeCmd.SilenceUsage = false
	})
	var out bytes.Buffer
	RunResumeCmd.SetOut(&out)
	RunResumeCmd.SetErr(io.Discard)
	RunResumeCmd.SetArgs(args)
	err := errhooks.Handle(RunResumeCmd, RunResumeCmd.Execute())
	if err == nil {
		return out.String(), 0
	}
	var status *output.ExitStatusError
	if !errors.As(err, &status) {
		t.Fatalf("unhandled error: %v", err)
	}
	return out.String(), status.Status
}

func TestRunResume(t *testing.T) {
	var (
		get           = "GET /runs/" + twoHopRunID
		resume        = "POST /runs/" + twoHopRunID + "/resume"
		userinfo      = "GET /oauth2/userinfo"
		consentLookup = "GET /api/identities/" + resumeUserID + "/consents"
		names         = "GET /api/identities"
	)
	for _, tc := range []struct {
		name     string
		run      string // the run document GET /runs/{run_id} returns
		consents string // the user's consents, if looked up
		args     []string
		format   string
		want     string
		status   int
		// The Flows and Auth requests made.
		flowReqs, authReqs []string
	}{
		{name: "active run", run: twoHopRunDoc, args: []string{twoHopRunID},
			want: twoHopRunRecord, flowReqs: []string{get, resume}, authReqs: []string{names}},
		{name: "inactive run, not for auth requirements", run: inactiveRun(t, `{"code": "ActionFailed", "description": "d"}`),
			args: []string{twoHopRunID}, want: twoHopRunRecord, flowReqs: []string{get, resume}, authReqs: []string{names}},
		{name: "consent present", run: inactiveRun(t, consentRequiredDetails), consents: consentsPresent,
			args: []string{twoHopRunID}, want: twoHopRunRecord,
			flowReqs: []string{get, resume}, authReqs: []string{userinfo, consentLookup, names}},
		{name: "consent missing", run: inactiveRun(t, consentRequiredDetails), consents: consentsMissing,
			args: []string{twoHopRunID}, want: consentMissingOutput, status: 4,
			flowReqs: []string{get}, authReqs: []string{userinfo, consentLookup}},
		{name: "consent missing, check skipped", run: inactiveRun(t, consentRequiredDetails),
			args: []string{"--skip-inactive-reason-check", twoHopRunID}, want: twoHopRunRecord,
			flowReqs: []string{get, resume}, authReqs: []string{names}},
		{name: "session requirement", run: inactiveRun(t, sessionRequiredDetails),
			args: []string{twoHopRunID}, want: sessionRequiredOutput, status: 4, flowReqs: []string{get}},
		{name: "session requirement, check skipped", run: inactiveRun(t, sessionRequiredDetails),
			args: []string{twoHopRunID, "--skip-inactive-reason-check"}, want: twoHopRunRecord,
			flowReqs: []string{get, resume}, authReqs: []string{names}},
		// -F json prints the run document, with no username lookups, and
		// the check's failure as in text.
		{name: "active run, JSON", run: twoHopRunDoc, args: []string{twoHopRunID}, format: "json",
			want: twoHopRunJSON, flowReqs: []string{get, resume}},
		{name: "consent present, JSON", run: inactiveRun(t, consentRequiredDetails), consents: consentsPresent,
			args: []string{twoHopRunID}, format: "json", want: twoHopRunJSON,
			flowReqs: []string{get, resume}, authReqs: []string{userinfo, consentLookup}},
		{name: "consent missing, JSON", run: inactiveRun(t, consentRequiredDetails), consents: consentsMissing,
			args: []string{twoHopRunID}, format: "json", want: consentMissingOutput, status: 4,
			flowReqs: []string{get}, authReqs: []string{userinfo, consentLookup}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetFlowsFlags(t)
			flowReqs, _ := useMockRecordServices(t, map[string]string{get: tc.run, resume: twoHopRunDoc})
			authReqs := useMockResumeAuth(t, tc.consents)
			format := tc.format
			if format == "" {
				format = "text"
			}
			out, status := runResume(t, format, tc.args...)
			if out != tc.want {
				t.Errorf("output:\n%s\nwant:\n%s", out, tc.want)
			}
			if status != tc.status {
				t.Errorf("exit status %d, want %d", status, tc.status)
			}
			if got, want := joinRequests(*flowReqs), strings.Join(tc.flowReqs, ", "); got != want {
				t.Errorf("Flows requests %s, want %s", got, want)
			}
			if len(*authReqs) != 0 || len(tc.authReqs) != 0 {
				if !reflect.DeepEqual(*authReqs, tc.authReqs) {
					t.Errorf("Auth requests %q, want %q", *authReqs, tc.authReqs)
				}
			}
			for _, r := range *flowReqs {
				if r.method == http.MethodPost && r.body != nil {
					t.Errorf("resume sent a body %v", r.body)
				}
			}
		})
	}
}

// TestRunResumeGetFails checks a failed GET of the run fails the command
// before anything is resumed.
func TestRunResumeGetFails(t *testing.T) {
	resetFlowsFlags(t)
	var reqs []string
	useMockFlows(t, func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error": {"code": "NOT_FOUND", "detail": "No run found"}}`)
	})
	useMockResumeAuth(t, "")
	_, err := runCmd(t, RunResumeCmd, "text", twoHopRunID)
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || !strings.Contains(err.Error(), "error getting run") {
		t.Errorf("err = %v, want the API error", err)
	}
	if want := []string{"GET /runs/" + twoHopRunID}; !reflect.DeepEqual(reqs, want) {
		t.Errorf("Flows requests %q, want %q", reqs, want)
	}
}
