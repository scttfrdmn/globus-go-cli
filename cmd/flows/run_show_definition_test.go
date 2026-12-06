// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	// runDefinitionFixture is GET_RUN_DEFINITION from globus-sdk 4.10.0
	// testing/data/flows/get_run_definition.py (with a fixed flow_id): its
	// definition has "States" before "StartAt", out of sorted order.
	runDefinitionFixture = `{"flow_id": "24bc4997-b483-4c25-a19c-64b0afc00743", "definition": {"States": {"no-op": {"End": true, "Type": "Pass"}}, "StartAt": "no-op"}, "input_schema": {}}`

	// runDefinitionOutput is the fixture as Python prints it with
	// json.dumps(data, indent=2, sort_keys=False), the Python CLI's
	// display(response, text_mode=display.JSON, sort_json_keys=False).
	runDefinitionOutput = "{\n  \"flow_id\": \"24bc4997-b483-4c25-a19c-64b0afc00743\",\n  \"definition\": {\n    \"States\": {\n      \"no-op\": {\n        \"End\": true,\n        \"Type\": \"Pass\"\n      }\n    },\n    \"StartAt\": \"no-op\"\n  },\n  \"input_schema\": {}\n}\n"
)

func TestRunShowDefinitionKeepsKeyOrder(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			var seen []string
			useMockFlows(t, func(w http.ResponseWriter, r *http.Request) {
				seen = append(seen, r.Method+" "+r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, runDefinitionFixture)
			})
			out, err := runCmd(t, RunShowDefinitionCmd, format, testRunID)
			if err != nil {
				t.Fatal(err)
			}
			if out != runDefinitionOutput {
				t.Errorf("output:\n%s\nwant:\n%s", out, runDefinitionOutput)
			}
			if want := "GET /runs/" + testRunID + "/definition"; strings.Join(seen, ", ") != want {
				t.Errorf("requests %v, want [%s]", seen, want)
			}
		})
	}
}
