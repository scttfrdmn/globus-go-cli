// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package timer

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
	// timerID stands for the (random) TIMER_ID of the globus-sdk timer
	// fixtures, and userID for the user of the mock Auth (the identity of
	// the auth.get_consents fixture).
	timerID = "8a6b7c2e-4f1d-11ee-9c3a-0242ac120002"
	userID  = "8ca28797-3541-4a5d-a264-05b00f91e608"

	// v1Timer is globus-sdk 4.10.0's V1_TIMER (timer.get_job), its results
	// cut to one run's status.
	v1Timer = `{"name": "example timer", "start": "2022-04-01T19:30:00+00:00", "stop_after": null, "interval": 864000.0,
	  "callback_url": "https://actions.automate.globus.org/transfer/transfer/run",
	  "callback_body": {"body": {"label": "example timer", "skip_source_errors": true, "sync_level": 3, "verify_checksum": true,
	    "source_endpoint_id": "aa752cea-8222-5bc8-acd9-555b090c0ccb", "destination_endpoint_id": "313ce13e-b597-5858-ae13-29e46fea26e6",
	    "transfer_items": [{"source_path": "/share/godata/file1.txt", "destination_path": "/~/file1.txt", "recursive": false}]}},
	  "inactive_reason": null, "scope": null, "job_id": "` + timerID + `", "status": "loaded",
	  "submitted_at": "2022-04-01T19:29:55.942546+00:00", "last_ran_at": "2022-04-01T19:30:07.103090+00:00",
	  "next_run": "2022-04-11T19:30:00+00:00", "n_runs": 1, "n_errors": 0,
	  "results": {"data": [{"data": {"action_id": "15jfdBESgveZQ", "status": "ACTIVE"}, "errors": null, "status": 202,
	    "ran_at": "2022-04-01T19:30:07.103090"}], "page_next": null}}`

	// requiredScope is the required scope of the TIMER_INACTIVE_GARE
	// fixture: the Transfer action provider's scope, which depends on
	// Transfer, which depends (optionally) on a collection's data_access.
	actionScope   = "https://auth.globus.org/scopes/actions.globus.org/transfer/transfer"
	transferAll   = "urn:globus:auth:scope:transfer.api.globus.org:all"
	dataAccess    = "https://auth.globus.org/scopes/543aade1-db97-4a4b-9bdf-0b58e78dfa69/data_access"
	requiredScope = actionScope + "[" + transferAll + "[*" + dataAccess + "]]"

	// inactiveUserReason is TIMER_INACTIVE_USER's inactive_reason;
	// inactiveGAREReason is TIMER_INACTIVE_GARE's; inactiveSessionReason is
	// that of the Python CLI's timer resume test for a session requirement.
	inactiveUserReason = `{"cause": "user", "detail": null}`
	inactiveGAREReason = `{"cause": "globus_auth_requirements", "detail": {"code": "ConsentRequired",
	  "authorization_parameters": {"session_message": "Missing required data_access consent", "required_scopes": ["` + requiredScope + `"]}}}`
	inactiveSessionReason = `{"cause": "globus_auth_requirements", "detail": {"code": "AuthorizationParameters",
	  "authorization_parameters": {"session_message": "Required identity: foo (GlobusID)", "session_required_identities": ["foo@globusid.org"]}}}`

	// resumeDoc is the timer.resume_job fixture's response.
	resumeDoc = `{"message": "Successfully resumed job ` + timerID + `."}`

	// consentsMissing are the user's consents when the required scope is
	// not met: the action provider's scope alone. consentsPresent add the
	// dependent Transfer and data_access consents.
	consentsMissing = `{"consents": [` + consentAction + `]}`
	consentsPresent = `{"consents": [` + consentAction + `, ` + consentTransfer + `, ` + consentDataAccess + `]}`
	consentAction   = `{"created": "2024-03-18T17:32:51.496893+00:00", "id": 100, "status": "approved", "updated": "2024-03-18T17:32:51.496893+00:00",
	  "allows_refresh": true, "dependency_path": [100], "scope_name": "` + actionScope + `", "atomically_revocable": false,
	  "effective_identity": "` + userID + `", "auto_approved": false, "last_used": "2024-03-18T17:34:04.719126+00:00",
	  "scope": "89ecabba-4acf-4e2e-a98d-ce592ccc2818", "client": "065db752-2f43-4fe1-a633-2ee68c9da889"}`
	consentTransfer = `{"created": "2024-03-18T17:32:51.496893+00:00", "id": 101, "status": "approved", "updated": "2024-03-18T17:32:51.496893+00:00",
	  "allows_refresh": true, "dependency_path": [100, 101], "scope_name": "` + transferAll + `", "atomically_revocable": false,
	  "effective_identity": "` + userID + `", "auto_approved": false, "last_used": "2024-03-18T17:34:04.719126+00:00",
	  "scope": "89ecabba-4acf-4e2e-a98d-ce592ccc2819", "client": "cf9f8938-fb72-439c-a70b-85addf1b8539"}`
	consentDataAccess = `{"created": "2024-03-18T17:32:51.496893+00:00", "id": 102, "status": "approved", "updated": "2024-03-18T17:32:51.496893+00:00",
	  "allows_refresh": true, "dependency_path": [100, 101, 102], "scope_name": "` + dataAccess + `", "atomically_revocable": true,
	  "effective_identity": "` + userID + `", "auto_approved": false, "last_used": "2024-03-18T17:33:05.178254+00:00",
	  "scope": "fe334c19-4fe6-4d03-ac73-8992beb231b6", "client": "2fbdda78-a599-4cb5-ac3d-1fbcfbc6a754"}`

	// resumedText and resumedJSON are the Python CLI's output for
	// resumeDoc; consentMissingOutput and sessionRequiredOutput are what
	// it prints (on stdout) when the check fails, exiting with status 4.
	resumedText          = "Successfully resumed job " + timerID + ".\n"
	resumedJSON          = "{\n  \"message\": \"Successfully resumed job " + timerID + ".\"\n}\n"
	consentMissingOutput = "This timer is missing a necessary consent in order to resume.\n\n" +
		"Please run:\n\n" +
		"  globus session consent '" + requiredScope + "'\n\n" +
		"to login with the required scopes.\n"
	sessionRequiredOutput = "This timer has additional authentication requirements that must be met in order to resume.\n\n" +
		"Please run:\n\n" +
		"    globus session update foo@globusid.org\n\n" +
		"to re-authenticate with the required identities.\n\n" +
		"* * *\n\n" +
		"After updating your session, resume the timer with:\n\n" +
		"    globus timer resume --skip-inactive-reason-check " + timerID + "\n\n"
)

// inactiveTimer returns v1Timer as an inactive timer with the
// inactive_reason reason, as the TIMER_INACTIVE_* fixtures are.
func inactiveTimer(t *testing.T, reason string) string {
	t.Helper()
	var timer map[string]interface{}
	if err := json.Unmarshal([]byte(v1Timer), &timer); err != nil {
		t.Fatal(err)
	}
	timer["status"] = "inactive"
	timer["inactive_reason"] = json.RawMessage(reason)
	b, err := json.Marshal(timer)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// timerRequest is a request the mock Timers service received.
type timerRequest struct {
	route string // "METHOD /path"
	body  map[string]interface{}
}

// useMockServices points the Timers requests at a mock that answers GET
// /jobs/{timerID} with timerDoc and POST /jobs/{timerID}/resume with
// resumeDoc, and the Auth client at a mock whose user is userID with the
// consents document consents ("" for none expected). It returns the Timers
// requests and the "METHOD /path" of each Auth request.
func useMockServices(t *testing.T, timerDoc, consents string) (*[]timerRequest, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var timerReqs []timerRequest
	timersSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := timerRequest{route: r.Method + " " + r.URL.Path}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			if err := json.Unmarshal(b, &req.body); err != nil {
				t.Errorf("request body %q: %v", b, err)
			}
		}
		mu.Lock()
		timerReqs = append(timerReqs, req)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch req.route {
		case "GET /jobs/" + timerID:
			_, _ = io.WriteString(w, timerDoc)
		case "POST /jobs/" + timerID + "/resume":
			_, _ = io.WriteString(w, resumeDoc)
		default:
			t.Errorf("unexpected Timers request %s", req.route)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(timersSrv.Close)
	origRaw := getRawConfig
	getRawConfig = func(context.Context) (*core.Config, error) {
		return &core.Config{BaseURL: timersSrv.URL, AccessToken: "test-token", Scopes: []string{"test"}}, nil
	}
	t.Cleanup(func() { getRawConfig = origRaw })

	var authReqs []string
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authReqs = append(authReqs, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth2/userinfo":
			_, _ = fmt.Fprintf(w, `{"sub": %q, "preferred_username": "foo@globusid.org"}`, userID)
		case "/api/identities/" + userID + "/consents":
			if consents == "" {
				t.Errorf("unexpected consents lookup")
			}
			_, _ = io.WriteString(w, consents)
		default:
			t.Errorf("unexpected Auth request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(authSrv.Close)
	origAuth := getAuthClient
	getAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: authSrv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getAuthClient = origAuth })
	return &timerReqs, &authReqs
}

// runResume runs timer resume with args in format, reporting an error
// through the root error hooks (with no usage message) as the CLI does. It
// returns stdout and the exit status.
func runResume(t *testing.T, format string, args ...string) (string, int) {
	t.Helper()
	viper.Set("format", format)
	ResumeCmd.SilenceUsage = true
	t.Cleanup(func() {
		viper.Set("format", "")
		ResumeCmd.SilenceUsage = false
		resumeSkipInactiveReasonCheck = false
	})
	var out bytes.Buffer
	ResumeCmd.SetOut(&out)
	ResumeCmd.SetErr(io.Discard)
	ResumeCmd.SetArgs(args)
	err := errhooks.Handle(ResumeCmd, ResumeCmd.Execute())
	if err == nil {
		return out.String(), 0
	}
	var status *output.ExitStatusError
	if !errors.As(err, &status) {
		t.Fatalf("unhandled error: %v", err)
	}
	return out.String(), status.Status
}

func TestResume(t *testing.T) {
	const (
		get           = "GET /jobs/" + timerID
		resume        = "POST /jobs/" + timerID + "/resume"
		userinfo      = "GET /oauth2/userinfo"
		consentLookup = "GET /api/identities/" + userID + "/consents"
	)
	for _, tc := range []struct {
		name     string
		timer    string // the timer document GET /jobs/{job_id} returns
		consents string // the user's consents, if looked up
		args     []string
		format   string
		want     string
		status   int
		// updateCredentials is the update_credentials resume sends, if it
		// resumes.
		updateCredentials bool
		// The Timers and Auth requests made.
		timerReqs, authReqs []string
	}{
		{name: "active timer", timer: v1Timer, args: []string{timerID},
			want: resumedText, timerReqs: []string{get, resume}},
		{name: "inactive by the user", timer: inactiveTimer(t, inactiveUserReason), args: []string{timerID},
			want: resumedText, timerReqs: []string{get, resume}},
		{name: "consent present", timer: inactiveTimer(t, inactiveGAREReason), consents: consentsPresent,
			args: []string{timerID}, want: resumedText, updateCredentials: true,
			timerReqs: []string{get, resume}, authReqs: []string{userinfo, consentLookup}},
		{name: "consent missing", timer: inactiveTimer(t, inactiveGAREReason), consents: consentsMissing,
			args: []string{timerID}, want: consentMissingOutput, status: 4,
			timerReqs: []string{get}, authReqs: []string{userinfo, consentLookup}},
		{name: "consent missing, check skipped", timer: inactiveTimer(t, inactiveGAREReason),
			args: []string{"--skip-inactive-reason-check", timerID}, want: resumedText, updateCredentials: true,
			timerReqs: []string{get, resume}},
		{name: "session requirement", timer: inactiveTimer(t, inactiveSessionReason),
			args: []string{timerID}, want: sessionRequiredOutput, status: 4, timerReqs: []string{get}},
		{name: "session requirement, check skipped", timer: inactiveTimer(t, inactiveSessionReason),
			args: []string{timerID, "--skip-inactive-reason-check"}, want: resumedText, updateCredentials: true,
			timerReqs: []string{get, resume}},
		// -F json prints the response document, and the check's failure
		// as in text.
		{name: "active timer, JSON", timer: v1Timer, args: []string{timerID}, format: "json",
			want: resumedJSON, timerReqs: []string{get, resume}},
		{name: "consent present, JSON", timer: inactiveTimer(t, inactiveGAREReason), consents: consentsPresent,
			args: []string{timerID}, format: "json", want: resumedJSON, updateCredentials: true,
			timerReqs: []string{get, resume}, authReqs: []string{userinfo, consentLookup}},
		{name: "consent missing, JSON", timer: inactiveTimer(t, inactiveGAREReason), consents: consentsMissing,
			args: []string{timerID}, format: "json", want: consentMissingOutput, status: 4,
			timerReqs: []string{get}, authReqs: []string{userinfo, consentLookup}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			timerReqs, authReqs := useMockServices(t, tc.timer, tc.consents)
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
			var routes []string
			for _, r := range *timerReqs {
				routes = append(routes, r.route)
				if r.route == resume {
					want := map[string]interface{}{"update_credentials": tc.updateCredentials}
					if !reflect.DeepEqual(r.body, want) {
						t.Errorf("resume body %v, want %v", r.body, want)
					}
				} else if r.body != nil {
					t.Errorf("%s sent a body %v", r.route, r.body)
				}
			}
			if got, want := strings.Join(routes, ", "), strings.Join(tc.timerReqs, ", "); got != want {
				t.Errorf("Timers requests %s, want %s", got, want)
			}
			if len(*authReqs) != 0 || len(tc.authReqs) != 0 {
				if !reflect.DeepEqual(*authReqs, tc.authReqs) {
					t.Errorf("Auth requests %q, want %q", *authReqs, tc.authReqs)
				}
			}
		})
	}
}

func TestTimerInactiveReason(t *testing.T) {
	for _, tc := range []struct {
		name, doc string
		want      bool
	}{
		{"active", v1Timer, false},
		{"inactive by the user", inactiveTimer(t, inactiveUserReason), false},
		{"inactive for auth requirements", inactiveTimer(t, inactiveGAREReason), true},
		{"no inactive reason", inactiveTimer(t, "null"), false},
		{"detail not a GARE", inactiveTimer(t, `{"cause": "globus_auth_requirements", "detail": {"code": "X"}}`), false},
		{"null detail", inactiveTimer(t, `{"cause": "globus_auth_requirements", "detail": null}`), false},
		{"not inactive", `{"status": "loaded", "inactive_reason": ` + inactiveGAREReason + `}`, false},
	} {
		gare, err := timerInactiveReason(json.RawMessage(tc.doc))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
		} else if (gare != nil) != tc.want {
			t.Errorf("%s: GARE %#v, want one: %v", tc.name, gare, tc.want)
		}
	}
}
