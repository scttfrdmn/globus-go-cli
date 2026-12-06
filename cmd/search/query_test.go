// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package search

import (
	"io"
	"net/http"
	"testing"

	"github.com/spf13/pflag"
)

// searchFixture is the search response from globus-sdk 4.10.0
// testing/data/search/search.py, with a second result added.
const searchFixture = `{"@datatype": "GSearchResult", "@version": "2017-09-01", "count": 2, "gmeta": [` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"foo": "bar"}, "entry_id": null, "matched_principal_sets": []}], "subject": "foo-bar"}, ` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"baz": 1}, "entry_id": null, "matched_principal_sets": []}], "subject": "https://example.org/déjà-vu"}` +
	`], "has_next_page": true, "offset": 0, "total": 10}`

// resetQueryFlags restores the search query flags after the test, since the
// command and its flag values are package state.
func resetQueryFlags(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		queryString, queryDocument, queryLimit, queryOffset, queryAdvanced = "", "", 10, 0, false
		QueryCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
	})
}

// TestQueryTextPrintsSubjects checks the text output of the Python CLI's
// search query: the subject of each result, one per line, and nothing else.
func TestQueryTextPrintsSubjects(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"results", searchFixture, "foo-bar\nhttps://example.org/déjà-vu\n"},
		{"no results", `{"count": 0, "gmeta": [], "has_next_page": false, "offset": 0, "total": 0}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetQueryFlags(t)
			var seen []string
			useSearchHandler(t, func(w http.ResponseWriter, r *http.Request) {
				seen = append(seen, r.Method+" "+r.URL.Path+" q="+r.URL.Query().Get("q"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.doc)
			})
			out, err := runSearchCmd(t, QueryCmd, "text", testIndexID, "-q", "foo")
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output %q, want %q", out, tc.want)
			}
			if want := "GET /index/" + testIndexID + "/search q=foo"; len(seen) != 1 || seen[0] != want {
				t.Errorf("requests %q, want [%q]", seen, want)
			}
		})
	}
}
