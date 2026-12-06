// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package search

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/search"
)

// useSearchHandler points getClient and the raw-document requests
// (getRawConfig) at handler for the duration of the test.
func useSearchHandler(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := func() *core.Config {
		return &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}}
	}
	orig, origRaw := getClient, getRawConfig
	getClient = func(ctx context.Context) (*search.Client, error) { return search.NewClient(ctx, cfg()) }
	getRawConfig = func(ctx context.Context) (*core.Config, error) { return cfg(), nil }
	t.Cleanup(func() { getClient, getRawConfig = orig, origRaw })
}

// runSearchCmd executes cmd with args in the given output format and returns
// its stdout.
func runSearchCmd(t *testing.T, cmd *cobra.Command, format string, args ...string) (string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

const testSubject = "https://example.org/déjà-vu"

// The golden outputs below were produced by Python 3 from the same documents:
// text as the Python CLI's search subject show prints it, json.dumps(entry,
// indent=2, separators=(",", ": ")) of the one entry (or of the list of
// entries otherwise), keeping key order; JSON as json.dumps(data, indent=2,
// sort_keys=True).
var subjectShowCases = []struct {
	name, doc, format, want string
}{
	{
		"one entry, text",
		`{"@datatype": "GMetaResult", "@version": "2019-08-27", "subject": "https://example.org/déjà-vu", "entries": [{"entry_id": null, "matched_principal_sets": [], "content": {"title": "Déjà vu <&>", "zeta": 1.50, "alpha": [3, 1, 2], "count": 12345678901234567890}}]}`,
		"text",
		"{\n  \"entry_id\": null,\n  \"matched_principal_sets\": [],\n  \"content\": {\n    \"title\": \"D\\u00e9j\\u00e0 vu <&>\",\n    \"zeta\": 1.5,\n    \"alpha\": [\n      3,\n      1,\n      2\n    ],\n    \"count\": 12345678901234567890\n  }\n}\n",
	},
	{
		"one entry, json",
		`{"@datatype": "GMetaResult", "@version": "2019-08-27", "subject": "https://example.org/déjà-vu", "entries": [{"entry_id": null, "matched_principal_sets": [], "content": {"title": "Déjà vu <&>", "zeta": 1.50, "alpha": [3, 1, 2], "count": 12345678901234567890}}]}`,
		"json",
		"{\n  \"@datatype\": \"GMetaResult\",\n  \"@version\": \"2019-08-27\",\n  \"entries\": [\n    {\n      \"content\": {\n        \"alpha\": [\n          3,\n          1,\n          2\n        ],\n        \"count\": 12345678901234567890,\n        \"title\": \"D\\u00e9j\\u00e0 vu <&>\",\n        \"zeta\": 1.5\n      },\n      \"entry_id\": null,\n      \"matched_principal_sets\": []\n    }\n  ],\n  \"subject\": \"https://example.org/d\\u00e9j\\u00e0-vu\"\n}\n",
	},
	{
		"two entries, text",
		`{"@datatype": "GMetaResult", "@version": "2019-08-27", "subject": "https://example.org/déjà-vu", "entries": [{"entry_id": "b", "content": {"z": 1, "a": 2}}, {"entry_id": "a", "content": {"y": true}}]}`,
		"text",
		"[\n  {\n    \"entry_id\": \"b\",\n    \"content\": {\n      \"z\": 1,\n      \"a\": 2\n    }\n  },\n  {\n    \"entry_id\": \"a\",\n    \"content\": {\n      \"y\": true\n    }\n  }\n]\n",
	},
	{
		"no entries, text",
		`{"subject": "https://example.org/déjà-vu", "entries": []}`,
		"text",
		"[]\n",
	},
}

func TestSubjectShowOutput(t *testing.T) {
	for _, tc := range subjectShowCases {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			useSearchHandler(t, func(w http.ResponseWriter, r *http.Request) {
				seen = append(seen, r.Method+" "+r.URL.Path+" "+r.URL.Query().Get("subject"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.doc)
			})
			out, err := runSearchCmd(t, SubjectShowCmd, tc.format, testIndexID, testSubject)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output:\n%s\nwant:\n%s", out, tc.want)
			}
			if want := "GET /index/" + testIndexID + "/subject " + testSubject; len(seen) != 1 || seen[0] != want {
				t.Errorf("requests %q, want [%q]", seen, want)
			}
		})
	}
}

func TestSubjectShowRequiresEntries(t *testing.T) {
	useSearchHandler(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"subject": "s"}`)
	})
	if _, err := runSearchCmd(t, SubjectShowCmd, "text", testIndexID, "s"); err == nil {
		t.Error("document without entries accepted, want an error")
	}
}
