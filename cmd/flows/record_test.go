// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata" // America/Chicago wherever the tests run

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

const (
	// twoHopFlowID and twoHopRunID are the flow and run of the globus-sdk
	// TWO_HOP_TRANSFER fixtures; recordRunID is the (fixed) run of RUN.
	twoHopFlowID = "24bc4997-b483-4c25-a19c-64b0afc00743"
	twoHopRunID  = "36ad9f9a-ad29-488f-beb4-c22ab729643a"
	recordRunID  = "1a3b5c7e-0000-4000-8000-0000000000a1"
)

// recordIdentities are the identities the mock Auth knows. The fixtures'
// other identities (a starter and the run monitor of the flow, the run
// manager of RUN, a run monitor of TWO_HOP_TRANSFER_RUN) are unknown to it,
// so they cannot be resolved.
var recordIdentities = map[string]string{
	"b44bddda-d274-11e5-978a-9f15789a8150": "flowowner@globus.org",
	"05d29dab-bd26-4510-9290-468972e8ac01": "admin@globus.org",
	"51abb9ce-6e05-4ab1-9a09-9c524313827c": "viewer@globus.org",
	"9a1b3c5e-0000-4000-8000-000000000004": "runmanager@globus.org",
	"9a1b3c5e-0000-4000-8000-000000000001": "user1@globus.org",
	"7d6064ef-5368-473a-b15b-e99c3561aa9b": "manager@globus.org",
	"58cf49f4-06ea-4b76-934c-d5c9f6c3ea9d": "monitor@globus.org",
}

// recordedRequest is a request the mock Flows service received.
type recordedRequest struct {
	method, path, query string
	body                map[string]interface{}
}

// String renders the request as "METHOD /path[?query]".
func (r recordedRequest) String() string {
	if r.query == "" {
		return r.method + " " + r.path
	}
	return r.method + " " + r.path + "?" + r.query
}

// useMockRecordServices points the Flows requests at a mock that answers
// each "METHOD /path" of routes with its document, and the Auth client at a
// mock that knows recordIdentities. It returns the Flows requests and the
// ids of each Auth lookup.
func useMockRecordServices(t *testing.T, routes map[string]string) (*[]recordedRequest, *[]string) {
	t.Helper()
	t.Setenv("COLUMNS", "80")
	chicago, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	origZone := localZone
	localZone = chicago
	t.Cleanup(func() { localZone = origZone })

	var mu sync.Mutex
	var flowReqs []recordedRequest
	useMockFlows(t, func(w http.ResponseWriter, r *http.Request) {
		req := recordedRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			if err := json.Unmarshal(b, &req.body); err != nil {
				t.Errorf("request body %q: %v", b, err)
			}
		}
		mu.Lock()
		flowReqs = append(flowReqs, req)
		mu.Unlock()
		doc, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s", req)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, doc)
	})

	var authReqs []string
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/identities" {
			t.Errorf("unexpected Auth request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ids := r.URL.Query().Get("ids")
		mu.Lock()
		authReqs = append(authReqs, ids)
		mu.Unlock()
		var docs []string
		for _, id := range strings.Split(ids, ",") {
			if name, ok := recordIdentities[id]; ok {
				docs = append(docs, fmt.Sprintf(`{"id": %q, "username": %q, "status": "used"}`, id, name))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"identities": [`+strings.Join(docs, ", ")+`]}`)
	}))
	t.Cleanup(authSrv.Close)
	origAuth := getAuthClient
	getAuthClient = func(ctx context.Context) (*auth.Client, error) {
		return auth.NewClient(ctx, &core.Config{BaseURL: authSrv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getAuthClient = origAuth })
	return &flowReqs, &authReqs
}

// resetFlowsFlags restores the flag variables the record tests set, which
// outlive one execution of the package-level commands.
func resetFlowsFlags(t *testing.T) {
	t.Cleanup(func() {
		createTitle, createDefinitionFile, createSchemaFile = "", "", ""
		updateSubtitle, updateDescription, updateSubscriptionID = "", "", ""
		deleteYes = false
		runShowIncludeFlowDescription = false
		startInputJSON, startWait = "", false
		runUpdateLabel = ""
	})
}

// definitionFile writes a flow definition to a file and returns its path.
func definitionFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "definition.json")
	if err := os.WriteFile(path, []byte(`{"StartAt": "a", "States": {"a": {"Type": "Pass", "End": true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// recordCase is a command whose response document is printed as a record.
type recordCase struct {
	name   string
	cmd    *cobra.Command
	args   []string
	route  string // the request made, "METHOD /path"
	query  string // its query, if any
	doc    string // the response document
	record string // the Python CLI's text output
	// lookups are the ids of each Auth lookup.
	lookups []string
}

// Each lookup asks for the principals the Python field definitions register
// (in document order), then for each one they do not register as it is
// rendered (flow starters). Identities Auth does not return are not asked
// for again.
var (
	flowLookups = []string{
		"b44bddda-d274-11e5-978a-9f15789a8150,05d29dab-bd26-4510-9290-468972e8ac01,51abb9ce-6e05-4ab1-9a09-9c524313827c," +
			"9a1b3c5e-0000-4000-8000-000000000004,9a1b3c5e-0000-4000-8000-000000000005",
		"d0a15d1b-28f5-42de-9463-b8b6540421b6",
	}
	runLookups       = []string{"9a1b3c5e-0000-4000-8000-000000000001,9a1b3c5e-0000-4000-8000-000000000002"}
	twoHopRunLookups = []string{
		"b44bddda-d274-11e5-978a-9f15789a8150,7d6064ef-5368-473a-b15b-e99c3561aa9b," +
			"58cf49f4-06ea-4b76-934c-d5c9f6c3ea9d,57088a17-d5cb-4cfa-871a-c5cce48f2aec",
	}
)

func recordCases(t *testing.T) []recordCase {
	return []recordCase{
		{"flows show", ShowCmd, []string{twoHopFlowID},
			"GET /flows/" + twoHopFlowID, "", flowShowDoc, flowShowRecord, flowLookups},
		{"flows create", CreateCmd, []string{"--title", "Multi Step Transfer", "--definition-file", definitionFile(t)},
			"POST /flows", "", flowCreateDoc, flowCreateRecord, flowLookups},
		{"flows update", UpdateCmd, []string{twoHopFlowID, "--subtitle", "Specifically, in two steps"},
			"PUT /flows/" + twoHopFlowID, "", flowUpdateDoc, flowUpdateRecord, flowLookups},
		{"flows delete", DeleteCmd, []string{twoHopFlowID, "--yes"},
			"DELETE /flows/" + twoHopFlowID, "", flowDeleteDoc, flowDeleteRecord, []string{"b44bddda-d274-11e5-978a-9f15789a8150"}},
		{"flows run show", RunShowCmd, []string{recordRunID},
			"GET /runs/" + recordRunID, "", runShowDoc, runShowRecord, runLookups},
		{"flows run show --include-flow-description", RunShowCmd, []string{recordRunID, "--include-flow-description"},
			"GET /runs/" + recordRunID, "include_flow_description=True", runShowDescDoc, runShowDescRecord, runLookups},
		{"flows start", StartCmd, []string{twoHopFlowID, "--input", "{}"},
			"POST /flows/" + twoHopFlowID + "/run", "", twoHopRunDoc, twoHopRunRecord, twoHopRunLookups},
		{"flows run update", RunUpdateCmd, []string{twoHopRunID, "--label", "Transfer all of these files!"},
			"PUT /runs/" + twoHopRunID, "", twoHopRunDoc, twoHopRunRecord, twoHopRunLookups},
		{"flows run cancel", RunCancelCmd, []string{twoHopRunID},
			"POST /runs/" + twoHopRunID + "/cancel", "", runCancelDoc, runCancelRecord, twoHopRunLookups},
		{"flows run resume", RunResumeCmd, []string{twoHopRunID},
			"POST /runs/" + twoHopRunID + "/resume", "", twoHopRunDoc, twoHopRunRecord, twoHopRunLookups},
		{"flows run delete", RunDeleteCmd, []string{twoHopRunID},
			"POST /runs/" + twoHopRunID + "/release", "", runDeleteDoc, runDeleteRecord, twoHopRunLookups},
	}
}

func TestRecordTextOutput(t *testing.T) {
	for _, tc := range recordCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			resetFlowsFlags(t)
			flowReqs, authReqs := useMockRecordServices(t, map[string]string{tc.route: tc.doc})
			out, err := runCmd(t, tc.cmd, "text", tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.record {
				t.Errorf("output:\n%s\nwant:\n%s", out, tc.record)
			}
			want := tc.route
			if tc.query != "" {
				want += "?" + tc.query
			}
			if len(*flowReqs) != 1 || (*flowReqs)[0].String() != want {
				t.Errorf("Flows requests %v, want [%s]", *flowReqs, want)
			}
			if !reflect.DeepEqual(*authReqs, tc.lookups) {
				t.Errorf("Auth lookups %q, want %q", *authReqs, tc.lookups)
			}
		})
	}
}

// TestRecordJSONOutput checks -F json prints the response document as
// returned, with no username lookups.
func TestRecordJSONOutput(t *testing.T) {
	golden := map[string]string{flowShowDoc: flowShowJSON, twoHopRunDoc: twoHopRunJSON}
	for _, tc := range recordCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			resetFlowsFlags(t)
			_, authReqs := useMockRecordServices(t, map[string]string{tc.route: tc.doc})
			out, err := runCmd(t, tc.cmd, "json", tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			if want, ok := golden[tc.doc]; ok && out != want {
				t.Errorf("output:\n%s\nwant:\n%s", out, want)
			}
			var got, want interface{}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("invalid JSON %q: %v", out, err)
			}
			if err := json.Unmarshal([]byte(tc.doc), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("output is not the response document:\n%s", out)
			}
			if len(*authReqs) != 0 {
				t.Errorf("no Auth lookups expected, got %q", *authReqs)
			}
		})
	}
}

// TestRecordAuthFailure checks a failed username lookup fails the command,
// as in Python, and prints no record.
func TestRecordAuthFailure(t *testing.T) {
	useMockRecordServices(t, map[string]string{"GET /flows/" + twoHopFlowID: flowShowDoc})
	getAuthClient = func(ctx context.Context) (*auth.Client, error) { return nil, fmt.Errorf("no auth login") }
	out, err := runCmd(t, ShowCmd, "text", twoHopFlowID)
	if err == nil || !strings.Contains(err.Error(), "no auth login") {
		t.Errorf("err = %v, want the Auth error", err)
	}
	if strings.Contains(out, "Flow ID") {
		t.Errorf("unexpected output %q", out)
	}
}

// TestRecordMissingAndOddValues checks values the record cannot format as
// expected: missing keys and nulls print None (FuzzyBool prints False), and
// values of the wrong type print as Python's str() does.
func TestRecordMissingAndOddValues(t *testing.T) {
	doc := `{"id": "f1", "title": null, "keywords": "solo", "flow_owner": 7, "created_at": "yesterday",
	  "updated_at": null, "flow_administrators": ["urn:globus:groups:id:g1", null, true],
	  "flow_starters": null, "authentication_policy_id": "", "subscription_id": 1.50}`
	useMockRecordServices(t, map[string]string{"GET /flows/f1": doc})
	out, err := runCmd(t, ShowCmd, "text", "f1")
	if err != nil {
		t.Fatal(err)
	}
	want := "Flow ID:                  f1\n" +
		"Title:                    None\n" +
		"Subtitle:                 None\n" +
		"Description:              None\n" +
		"Keywords:                 solo\n" +
		"Owner:                    7\n" +
		"High Assurance:           False\n" +
		"Authentication Policy ID: \n" +
		"Subscription ID:          1.5\n" +
		"Created At:               yesterday\n" +
		"Updated At:               None\n" +
		"Administrators:           Globus Group (g1), None, True\n" +
		"Viewers:                  None\n" +
		"Starters:                 None\n" +
		"Run Managers:             None\n" +
		"Run Monitors:             None\n"
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
}

// TestStartWaitPrintsEndedRun checks start --wait (a Go CLI extension) polls
// the run until it has ended and prints that run.
func TestStartWaitPrintsEndedRun(t *testing.T) {
	resetFlowsFlags(t)
	origInterval := startPollInterval
	startPollInterval = time.Millisecond
	t.Cleanup(func() { startPollInterval = origInterval })
	flowReqs, _ := useMockRecordServices(t, map[string]string{
		"POST /flows/" + twoHopFlowID + "/run": twoHopRunDoc,
		"GET /runs/" + twoHopRunID:             runDeleteDoc,
	})
	for _, format := range []string{"text", "json"} {
		*flowReqs = nil
		out, err := runCmd(t, StartCmd, format, twoHopFlowID, "--input", "{}", "--wait")
		if err != nil {
			t.Fatal(err)
		}
		if format == "text" && out != runDeleteRecord {
			t.Errorf("output:\n%s\nwant:\n%s", out, runDeleteRecord)
		}
		if format == "json" && !strings.Contains(out, `"status": "SUCCEEDED"`) {
			t.Errorf("JSON output is not the ended run:\n%s", out)
		}
		want := "POST /flows/" + twoHopFlowID + "/run, GET /runs/" + twoHopRunID
		if got := joinRequests(*flowReqs); got != want {
			t.Errorf("requests %s, want %s", got, want)
		}
	}
}

// TestCreateDefaultsInputSchema checks flows create sends an empty input
// schema when none is given, as the Python CLI does.
func TestCreateDefaultsInputSchema(t *testing.T) {
	resetFlowsFlags(t)
	flowReqs, _ := useMockRecordServices(t, map[string]string{"POST /flows": flowCreateDoc})
	if _, err := runCmd(t, CreateCmd, "json", "--title", "T", "--definition-file", definitionFile(t)); err != nil {
		t.Fatal(err)
	}
	body := (*flowReqs)[0].body
	if schema, ok := body["input_schema"].(map[string]interface{}); !ok || len(schema) != 0 {
		t.Errorf("input_schema = %#v, want {}", body["input_schema"])
	}
	if body["title"] != "T" || body["definition"] == nil {
		t.Errorf("unexpected body %v", body)
	}
}

func TestDateFormat(t *testing.T) {
	chicago, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	origZone := localZone
	localZone = chicago
	t.Cleanup(func() { localZone = origZone })
	for in, want := range dateCases {
		if got := dateFormat(in); got != want {
			t.Errorf("dateFormat(%q) = %q, want %q", in, got, want)
		}
	}
	for _, v := range []interface{}{nil, json.Number("5"), true} {
		if got, want := dateFormat(v), pyStr(v); got != want {
			t.Errorf("dateFormat(%v) = %q, want %q", v, got, want)
		}
	}
}

// joinRequests renders requests as "METHOD /path, ...".
func joinRequests(reqs []recordedRequest) string {
	var b bytes.Buffer
	for i, r := range reqs {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(r.String())
	}
	return b.String()
}
