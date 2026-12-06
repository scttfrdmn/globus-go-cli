// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

const (
	// testRunID is the run ID of the globus-sdk 4.10.0 get_run_logs fixture.
	testRunID = "cfdaf0a4-0931-40af-b974-b619ce69f401"

	// runLogsFixture is RUN_LOGS_RESPONSE from globus-sdk 4.10.0
	// testing/data/flows/get_run_logs.py, as the service would send it.
	runLogsFixture = `{"limit": 10, "has_next_page": false, "entries": [` +
		`{"time": "2023-04-25T18:54:30.683000+00:00", "code": "FlowStarted", "description": "The Flow Instance started execution", "details": {"input": {}}}, ` +
		`{"time": "2023-04-25T18:54:30.715000+00:00", "code": "ActionStarted", "description": "State SyncHelloWorld of type Action started", "details": {"state_name": "SyncHelloWorld", "state_type": "Action", "input": {"echo_string": "sync!"}}}, ` +
		`{"time": "2023-04-25T18:54:31.850000+00:00", "code": "ActionCompleted", "description": "State SyncHelloWorld of type Action completed", "details": {"state_name": "SyncHelloWorld", "state_type": "Action", "output": {"action_id": "19NqhOnDlt2Y3", "completion_time": "2023-04-25T18:54:31.341170+00:00", "creator_id": "urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54", "details": {"Hello": "World", "hello": "sync!"}, "display_status": "SUCCEEDED", "label": null, "manage_by": [], "monitor_by": [], "release_after": null, "start_time": "2023-04-25T18:54:31.340484+00:00", "status": "SUCCEEDED", "state_name": "SyncHelloWorld"}}}, ` +
		`{"time": "2023-04-25T18:54:31.913000+00:00", "code": "FlowSucceeded", "description": "The Flow Instance completed successfully", "details": {"output": {"action_id": "19NqhOnDlt2Y3", "completion_time": "2023-04-25T18:54:31.341170+00:00", "creator_id": "urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54", "details": {"Hello": "World", "hello": "sync!"}, "display_status": "SUCCEEDED", "label": null, "manage_by": [], "monitor_by": [], "release_after": null, "start_time": "2023-04-25T18:54:31.340484+00:00", "status": "SUCCEEDED", "state_name": "SyncHelloWorld"}}}]}`
)

// The golden outputs below were produced by Python 3 from the fixture as the
// Python CLI's show-logs prints it: its TablePrinter without --details, and
// with --details its RecordListPrinter over entries whose details are
// json.dumps(details); as JSON, json.dumps(data, indent=2, sort_keys=True).
const (
	runLogsTable = "Time                             | Code            | Description                                  \n" +
		"-------------------------------- | --------------- | ---------------------------------------------\n" +
		"2023-04-25T18:54:30.683000+00:00 | FlowStarted     | The Flow Instance started execution          \n" +
		"2023-04-25T18:54:30.715000+00:00 | ActionStarted   | State SyncHelloWorld of type Action started  \n" +
		"2023-04-25T18:54:31.850000+00:00 | ActionCompleted | State SyncHelloWorld of type Action completed\n" +
		"2023-04-25T18:54:31.913000+00:00 | FlowSucceeded   | The Flow Instance completed successfully     \n"

	runLogsRecords = "Time:        2023-04-25T18:54:30.683000+00:00\nCode:        FlowStarted\nDescription: The Flow Instance started execution\nDetails:     {\"input\": {}}\n\nTime:        2023-04-25T18:54:30.715000+00:00\nCode:        ActionStarted\nDescription: State SyncHelloWorld of type Action started\nDetails:     {\"state_name\": \"SyncHelloWorld\", \"state_type\": \"Action\", \"input\": {\"echo_string\": \"sync!\"}}\n\nTime:        2023-04-25T18:54:31.850000+00:00\nCode:        ActionCompleted\nDescription: State SyncHelloWorld of type Action completed\nDetails:     {\"state_name\": \"SyncHelloWorld\", \"state_type\": \"Action\", \"output\": {\"action_id\": \"19NqhOnDlt2Y3\", \"completion_time\": \"2023-04-25T18:54:31.341170+00:00\", \"creator_id\": \"urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54\", \"details\": {\"Hello\": \"World\", \"hello\": \"sync!\"}, \"display_status\": \"SUCCEEDED\", \"label\": null, \"manage_by\": [], \"monitor_by\": [], \"release_after\": null, \"start_time\": \"2023-04-25T18:54:31.340484+00:00\", \"status\": \"SUCCEEDED\", \"state_name\": \"SyncHelloWorld\"}}\n\nTime:        2023-04-25T18:54:31.913000+00:00\nCode:        FlowSucceeded\nDescription: The Flow Instance completed successfully\nDetails:     {\"output\": {\"action_id\": \"19NqhOnDlt2Y3\", \"completion_time\": \"2023-04-25T18:54:31.341170+00:00\", \"creator_id\": \"urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54\", \"details\": {\"Hello\": \"World\", \"hello\": \"sync!\"}, \"display_status\": \"SUCCEEDED\", \"label\": null, \"manage_by\": [], \"monitor_by\": [], \"release_after\": null, \"start_time\": \"2023-04-25T18:54:31.340484+00:00\", \"status\": \"SUCCEEDED\", \"state_name\": \"SyncHelloWorld\"}}\n"

	runLogsJSON = "{\n  \"entries\": [\n    {\n      \"code\": \"FlowStarted\",\n      \"description\": \"The Flow Instance started execution\",\n      \"details\": {\n        \"input\": {}\n      },\n      \"time\": \"2023-04-25T18:54:30.683000+00:00\"\n    },\n    {\n      \"code\": \"ActionStarted\",\n      \"description\": \"State SyncHelloWorld of type Action started\",\n      \"details\": {\n        \"input\": {\n          \"echo_string\": \"sync!\"\n        },\n        \"state_name\": \"SyncHelloWorld\",\n        \"state_type\": \"Action\"\n      },\n      \"time\": \"2023-04-25T18:54:30.715000+00:00\"\n    },\n    {\n      \"code\": \"ActionCompleted\",\n      \"description\": \"State SyncHelloWorld of type Action completed\",\n      \"details\": {\n        \"output\": {\n          \"action_id\": \"19NqhOnDlt2Y3\",\n          \"completion_time\": \"2023-04-25T18:54:31.341170+00:00\",\n          \"creator_id\": \"urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54\",\n          \"details\": {\n            \"Hello\": \"World\",\n            \"hello\": \"sync!\"\n          },\n          \"display_status\": \"SUCCEEDED\",\n          \"label\": null,\n          \"manage_by\": [],\n          \"monitor_by\": [],\n          \"release_after\": null,\n          \"start_time\": \"2023-04-25T18:54:31.340484+00:00\",\n          \"state_name\": \"SyncHelloWorld\",\n          \"status\": \"SUCCEEDED\"\n        },\n        \"state_name\": \"SyncHelloWorld\",\n        \"state_type\": \"Action\"\n      },\n      \"time\": \"2023-04-25T18:54:31.850000+00:00\"\n    },\n    {\n      \"code\": \"FlowSucceeded\",\n      \"description\": \"The Flow Instance completed successfully\",\n      \"details\": {\n        \"output\": {\n          \"action_id\": \"19NqhOnDlt2Y3\",\n          \"completion_time\": \"2023-04-25T18:54:31.341170+00:00\",\n          \"creator_id\": \"urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54\",\n          \"details\": {\n            \"Hello\": \"World\",\n            \"hello\": \"sync!\"\n          },\n          \"display_status\": \"SUCCEEDED\",\n          \"label\": null,\n          \"manage_by\": [],\n          \"monitor_by\": [],\n          \"release_after\": null,\n          \"start_time\": \"2023-04-25T18:54:31.340484+00:00\",\n          \"state_name\": \"SyncHelloWorld\",\n          \"status\": \"SUCCEEDED\"\n        }\n      },\n      \"time\": \"2023-04-25T18:54:31.913000+00:00\"\n    }\n  ]\n}\n"

	runLogsDetailsJSON = "[\n  {\n    \"code\": \"FlowStarted\",\n    \"description\": \"The Flow Instance started execution\",\n    \"details\": \"{\\\"input\\\": {}}\",\n    \"time\": \"2023-04-25T18:54:30.683000+00:00\"\n  },\n  {\n    \"code\": \"ActionStarted\",\n    \"description\": \"State SyncHelloWorld of type Action started\",\n    \"details\": \"{\\\"state_name\\\": \\\"SyncHelloWorld\\\", \\\"state_type\\\": \\\"Action\\\", \\\"input\\\": {\\\"echo_string\\\": \\\"sync!\\\"}}\",\n    \"time\": \"2023-04-25T18:54:30.715000+00:00\"\n  },\n  {\n    \"code\": \"ActionCompleted\",\n    \"description\": \"State SyncHelloWorld of type Action completed\",\n    \"details\": \"{\\\"state_name\\\": \\\"SyncHelloWorld\\\", \\\"state_type\\\": \\\"Action\\\", \\\"output\\\": {\\\"action_id\\\": \\\"19NqhOnDlt2Y3\\\", \\\"completion_time\\\": \\\"2023-04-25T18:54:31.341170+00:00\\\", \\\"creator_id\\\": \\\"urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54\\\", \\\"details\\\": {\\\"Hello\\\": \\\"World\\\", \\\"hello\\\": \\\"sync!\\\"}, \\\"display_status\\\": \\\"SUCCEEDED\\\", \\\"label\\\": null, \\\"manage_by\\\": [], \\\"monitor_by\\\": [], \\\"release_after\\\": null, \\\"start_time\\\": \\\"2023-04-25T18:54:31.340484+00:00\\\", \\\"status\\\": \\\"SUCCEEDED\\\", \\\"state_name\\\": \\\"SyncHelloWorld\\\"}}\",\n    \"time\": \"2023-04-25T18:54:31.850000+00:00\"\n  },\n  {\n    \"code\": \"FlowSucceeded\",\n    \"description\": \"The Flow Instance completed successfully\",\n    \"details\": \"{\\\"output\\\": {\\\"action_id\\\": \\\"19NqhOnDlt2Y3\\\", \\\"completion_time\\\": \\\"2023-04-25T18:54:31.341170+00:00\\\", \\\"creator_id\\\": \\\"urn:globus:auth:identity:944cfbe8-60f8-474d-a634-a0c1ad543a54\\\", \\\"details\\\": {\\\"Hello\\\": \\\"World\\\", \\\"hello\\\": \\\"sync!\\\"}, \\\"display_status\\\": \\\"SUCCEEDED\\\", \\\"label\\\": null, \\\"manage_by\\\": [], \\\"monitor_by\\\": [], \\\"release_after\\\": null, \\\"start_time\\\": \\\"2023-04-25T18:54:31.340484+00:00\\\", \\\"status\\\": \\\"SUCCEEDED\\\", \\\"state_name\\\": \\\"SyncHelloWorld\\\"}}\",\n    \"time\": \"2023-04-25T18:54:31.913000+00:00\"\n  }\n]\n"
)

// mockRunLogs serves the run log pages (by marker; "" is the first page) and
// GET /runs/{id} for testRunID, recording each request's path and query.
func mockRunLogs(t *testing.T, pages map[string]string) *[]string {
	t.Helper()
	var seen []string
	useMockFlows(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/runs/" + testRunID + "/log":
			page, ok := pages[r.URL.Query().Get("marker")]
			if !ok {
				t.Errorf("unexpected marker in %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, page)
		case "/runs/" + testRunID:
			_, _ = io.WriteString(w, `{"run_id": "`+testRunID+`", "status": "INACTIVE"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return &seen
}

func TestRunShowLogsOutput(t *testing.T) {
	// The Python CLI's plain TablePrinter, which the folded printer matches
	// on a wide terminal.
	t.Setenv(output.FoldTablesEnvVar, "false")
	cases := []struct {
		name, format string
		args         []string
		want         string
	}{
		{"text table", "text", nil, runLogsTable},
		{"text records with details", "text", []string{"--details"}, runLogsRecords},
		{"json", "json", nil, runLogsJSON},
		{"json with details", "json", []string{"--details"}, runLogsDetailsJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seen := mockRunLogs(t, map[string]string{"": runLogsFixture})
			out, err := runCmd(t, newRunShowLogsCmd(), tc.format, append([]string{testRunID}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output:\n%s\nwant:\n%s", out, tc.want)
			}
			// One page of logs, then the run itself for its status.
			want := []string{"/runs/" + testRunID + "/log?limit=100", "/runs/" + testRunID + "?"}
			if strings.Join(*seen, " ") != strings.Join(want, " ") {
				t.Errorf("requests %v, want %v", *seen, want)
			}
		})
	}
}

func TestRunShowLogsLimitAndReverse(t *testing.T) {
	entry := func(code string) string {
		return `{"time": "t", "code": "` + code + `", "description": "d", "details": {}}`
	}
	seen := mockRunLogs(t, map[string]string{
		"":   `{"has_next_page": true, "marker": "m2", "entries": [` + entry("A") + `, ` + entry("B") + `]}`,
		"m2": `{"has_next_page": false, "entries": [` + entry("C") + `, ` + entry("D") + `]}`,
	})
	out, err := runCmd(t, newRunShowLogsCmd(), "json", testRunID, "--limit", "3", "--reverse")
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"A", "B", "C"} {
		if !strings.Contains(out, `"code": "`+code+`"`) {
			t.Errorf("output missing entry %s:\n%s", code, out)
		}
	}
	if strings.Contains(out, `"code": "D"`) {
		t.Errorf("entry beyond --limit printed:\n%s", out)
	}
	want := []string{
		"/runs/" + testRunID + "/log?limit=4&reverse_order=true",
		"/runs/" + testRunID + "/log?limit=4&marker=m2&reverse_order=true",
		"/runs/" + testRunID + "?",
	}
	if strings.Join(*seen, " ") != strings.Join(want, " ") {
		t.Errorf("requests %v, want %v", *seen, want)
	}
}

func TestRunShowLogsRejectsLimit(t *testing.T) {
	useMockFlows(t, func(w http.ResponseWriter, r *http.Request) { t.Error("no request expected") })
	if _, err := runCmd(t, newRunShowLogsCmd(), "text", testRunID, "--limit", "0"); err == nil {
		t.Error("--limit 0 accepted, want an error")
	}
}
