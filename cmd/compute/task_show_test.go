// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package compute

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/compute"
)

const testTaskID = "4c1d2f3e-5a6b-11ee-8c99-0242ac120002"

// TestTaskShowResultJSON checks the Result block of compute task show text
// output (a Go extension: the Python CLI has no compute commands), which is
// written as the Python CLI's JSON printer writes JSON, json.dumps(result,
// indent=2, sort_keys=True), indented two spaces. The golden blocks were
// produced by Python 3 from the same results.
func TestTaskShowResultJSON(t *testing.T) {
	cases := []struct{ name, result, want string }{
		{
			// The result of TASK_DOC in globus-sdk 4.10.0
			// testing/data/compute/_common.py.
			"string result", `"10000"`,
			"\nResult:\n  \"10000\"\n",
		},
		{
			"object result", `{"zéta": [1.50, 2], "alpha": {"b": null, "a": true}}`,
			"\nResult:\n  {\n    \"alpha\": {\n      \"a\": true,\n      \"b\": null\n    },\n    \"z\\u00e9ta\": [\n      1.5,\n      2\n    ]\n  }\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = append(seen, r.Method+" "+r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"task_id": "`+testTaskID+`", "status": "success", "result": `+tc.result+`, "completion_t": "1677183605.212898"}`)
			}))
			t.Cleanup(srv.Close)
			orig := getClient
			getClient = func(ctx context.Context) (*compute.Client, error) {
				return compute.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
			}
			t.Cleanup(func() { getClient = orig })

			viper.Set("format", "text")
			t.Cleanup(func() { viper.Set("format", "") })
			var out bytes.Buffer
			TaskShowCmd.SetOut(&out)
			TaskShowCmd.SetErr(io.Discard)
			TaskShowCmd.SetArgs([]string{testTaskID})
			if err := TaskShowCmd.Execute(); err != nil {
				t.Fatal(err)
			}

			wantPrefix := "Task Details\n============\n\nTask ID:       " + testTaskID + "\nStatus:        success\n"
			if got := out.String(); got != wantPrefix+tc.want {
				t.Errorf("output:\n%s\nwant:\n%s", got, wantPrefix+tc.want)
			}
			if want := "GET /v2/tasks/" + testTaskID; strings.Join(seen, ", ") != want {
				t.Errorf("requests %v, want [%s]", seen, want)
			}
		})
	}
}
