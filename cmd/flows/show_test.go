// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// The JSON blocks of the text output of flows show, flows run show and
// flows start --wait are written as the Python CLI's JSON printer writes
// them, json.dumps(v, indent=2, sort_keys=True), indented two spaces. The
// golden blocks below were produced by Python 3 from the same documents.

const (
	testFlowID = "24bc4997-b483-4c25-a19c-64b0afc00743"

	showFlowFixture = `{"id": "` + testFlowID + `", "title": "Multi Step Transfer", ` +
		`"definition": {"StartAt": "Transfer1", "States": {"Transfer1": {"Type": "Pass", "End": true, "Comment": "café <&>"}}, "Comment": "Two step transfer"}, ` +
		`"input_schema": {"type": "object", "required": ["b", "a"], "additionalProperties": false}}`

	showFlowJSONBlocks = "\nDefinition:\n  {\n    \"Comment\": \"Two step transfer\",\n    \"StartAt\": \"Transfer1\",\n    \"States\": {\n      \"Transfer1\": {\n        \"Comment\": \"caf\\u00e9 <&>\",\n        \"End\": true,\n        \"Type\": \"Pass\"\n      }\n    }\n  }\n\nInput Schema:\n  {\n    \"additionalProperties\": false,\n    \"required\": [\n      \"b\",\n      \"a\"\n    ],\n    \"type\": \"object\"\n  }\n"

	// runDetailsFixture is RUN_DETAILS from globus-sdk 4.10.0
	// testing/data/flows/_common.py, with fixed principal IDs.
	runDetailsFixture = `{"code": "FlowSucceeded", "description": "The Flow run reached a successful completion state", "output": {"HelloResult": {"action_id": "6RxDm1JOQnG2", "completion_time": "2023-04-11T20:01:22.340594+00:00", "creator_id": "urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001", "details": {"Hello": "World", "hello": "foo"}, "display_status": "SUCCEEDED", "label": "My Cool Run", "manage_by": ["urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002"], "monitor_by": ["urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003"], "release_after": null, "start_time": "2023-04-11T20:01:19.660251+00:00", "state_name": "RunHelloWorld", "status": "SUCCEEDED"}, "input": {"echo_string": "foo", "sleep": 2}}}`

	runDetailsJSONBlock = "\nDetails:\n  {\n    \"code\": \"FlowSucceeded\",\n    \"description\": \"The Flow run reached a successful completion state\",\n    \"output\": {\n      \"HelloResult\": {\n        \"action_id\": \"6RxDm1JOQnG2\",\n        \"completion_time\": \"2023-04-11T20:01:22.340594+00:00\",\n        \"creator_id\": \"urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000001\",\n        \"details\": {\n          \"Hello\": \"World\",\n          \"hello\": \"foo\"\n        },\n        \"display_status\": \"SUCCEEDED\",\n        \"label\": \"My Cool Run\",\n        \"manage_by\": [\n          \"urn:globus:auth:identity:9a1b3c5e-0000-4000-8000-000000000002\"\n        ],\n        \"monitor_by\": [\n          \"urn:globus:groups:id:9a1b3c5e-0000-4000-8000-000000000003\"\n        ],\n        \"release_after\": null,\n        \"start_time\": \"2023-04-11T20:01:19.660251+00:00\",\n        \"state_name\": \"RunHelloWorld\",\n        \"status\": \"SUCCEEDED\"\n      },\n      \"input\": {\n        \"echo_string\": \"foo\",\n        \"sleep\": 2\n      }\n    }\n  }\n"
)

// serveJSON answers every request with doc.
func serveJSON(doc string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, doc)
	}
}

func TestShowFlowJSONBlocks(t *testing.T) {
	useMockFlows(t, serveJSON(showFlowFixture))
	out, err := runCmd(t, ShowCmd, "text", testFlowID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, "\n"+showFlowJSONBlocks) {
		t.Errorf("output:\n%s\nwant it to end with:\n%s", out, showFlowJSONBlocks)
	}
}

func TestRunShowDetailsJSONBlock(t *testing.T) {
	useMockFlows(t, serveJSON(`{"run_id": "`+testRunID+`", "status": "SUCCEEDED", "details": `+runDetailsFixture+`}`))
	out, err := runCmd(t, RunShowCmd, "text", testRunID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, "\n"+runDetailsJSONBlock) {
		t.Errorf("output:\n%s\nwant it to end with:\n%s", out, runDetailsJSONBlock)
	}
}

func TestStartWaitDetailsJSONBlock(t *testing.T) {
	useMockFlows(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/flows/" + testFlowID + "/run":
			_, _ = io.WriteString(w, `{"run_id": "`+testRunID+`", "flow_id": "`+testFlowID+`", "status": "ACTIVE"}`)
		case "/runs/" + testRunID:
			_, _ = io.WriteString(w, `{"run_id": "`+testRunID+`", "status": "SUCCEEDED", "details": `+runDetailsFixture+`}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
	t.Cleanup(func() { startInputJSON, startWait = "", false })
	out, err := runCmd(t, StartCmd, "text", testFlowID, "--input", "{}", "--wait")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, "\n"+runDetailsJSONBlock) {
		t.Errorf("output:\n%s\nwant it to end with:\n%s", out, runDetailsJSONBlock)
	}
}
