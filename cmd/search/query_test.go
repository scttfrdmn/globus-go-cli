// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package search

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// upstreamSearchFixture is the response of globus-sdk 4.10.0's
// testing/data/search/search.py (GET) and post_search.py (POST), which are
// the same document.
const upstreamSearchFixture = `{"@datatype": "GSearchResult", "@version": "2017-09-01", "count": 1, "gmeta": [` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"foo": "bar"}, "entry_id": null, "matched_principal_sets": []}], "subject": "foo-bar"}` +
	`], "has_next_page": true, "offset": 0, "total": 10}`

// upstreamSearchJSON is json.dumps(upstreamSearchFixture, indent=2,
// sort_keys=True), as Python's -F json prints it.
const upstreamSearchJSON = "{\n  \"@datatype\": \"GSearchResult\",\n  \"@version\": \"2017-09-01\",\n  \"count\": 1,\n  \"gmeta\": [\n    {\n      \"@datatype\": \"GMetaResult\",\n      \"@version\": \"2019-08-27\",\n      \"entries\": [\n        {\n          \"content\": {\n            \"foo\": \"bar\"\n          },\n          \"entry_id\": null,\n          \"matched_principal_sets\": []\n        }\n      ],\n      \"subject\": \"foo-bar\"\n    }\n  ],\n  \"has_next_page\": true,\n  \"offset\": 0,\n  \"total\": 10\n}\n"

// searchFixture is the search response from globus-sdk 4.10.0
// testing/data/search/search.py, with a second result added.
const searchFixture = `{"@datatype": "GSearchResult", "@version": "2017-09-01", "count": 2, "gmeta": [` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"foo": "bar"}, "entry_id": null, "matched_principal_sets": []}], "subject": "foo-bar"}, ` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"baz": 1}, "entry_id": null, "matched_principal_sets": []}], "subject": "https://example.org/déjà-vu"}` +
	`], "has_next_page": true, "offset": 0, "total": 10}`

// facetedSearchFixture is searchFixture with facet results and a field no
// SDK type models.
const facetedSearchFixture = `{"@datatype": "GSearchResult", "@version": "2017-09-01", "count": 2, "gmeta": [` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"foo": "bar"}, "entry_id": null, "matched_principal_sets": []}], "subject": "foo-bar"}, ` +
	`{"@datatype": "GMetaResult", "@version": "2019-08-27", "entries": [{"content": {"baz": 1}, "entry_id": null, "matched_principal_sets": []}], "subject": "https://example.org/déjà-vu"}` +
	`], "has_next_page": true, "offset": 0, "total": 10, ` +
	`"facet_results": [{"name": "Size", "value": 1.50, "buckets": [{"count": 12345678901234567890, "value": "<&>"}]}], "zz_extra": {"b": 1, "a": 2}}`

// facetedSearchJSON is json.dumps(json.loads(facetedSearchFixture),
// indent=2, sort_keys=True), produced by Python 3.
const facetedSearchJSON = "{\n  \"@datatype\": \"GSearchResult\",\n  \"@version\": \"2017-09-01\",\n  \"count\": 2,\n  \"facet_results\": [\n    {\n      \"buckets\": [\n        {\n          \"count\": 12345678901234567890,\n          \"value\": \"<&>\"\n        }\n      ],\n      \"name\": \"Size\",\n      \"value\": 1.5\n    }\n  ],\n  \"gmeta\": [\n    {\n      \"@datatype\": \"GMetaResult\",\n      \"@version\": \"2019-08-27\",\n      \"entries\": [\n        {\n          \"content\": {\n            \"foo\": \"bar\"\n          },\n          \"entry_id\": null,\n          \"matched_principal_sets\": []\n        }\n      ],\n      \"subject\": \"foo-bar\"\n    },\n    {\n      \"@datatype\": \"GMetaResult\",\n      \"@version\": \"2019-08-27\",\n      \"entries\": [\n        {\n          \"content\": {\n            \"baz\": 1\n          },\n          \"entry_id\": null,\n          \"matched_principal_sets\": []\n        }\n      ],\n      \"subject\": \"https://example.org/d\\u00e9j\\u00e0-vu\"\n    }\n  ],\n  \"has_next_page\": true,\n  \"offset\": 0,\n  \"total\": 10,\n  \"zz_extra\": {\n    \"a\": 2,\n    \"b\": 1\n  }\n}\n"

// queryDocumentFixture is a query document with filters, facets and sort
// (the post_search example in globus-sdk 4.10.0), plus a field the SDK's
// SearchQuery type doesn't model and numbers that a float64 can't hold.
const queryDocumentFixture = `{"q": "user query", "filters": [{"type": "range", "field_name": "path.to.date", "values": [{"from": "*", "to": "2014-11-07"}]}], ` +
	`"facets": [{"name": "Publication Date", "field_name": "path.to.date", "type": "date_histogram", "date_interval": "year"}], ` +
	`"sort": [{"field_name": "path.to.date", "order": "asc"}], "limit": 3, "advanced": true, ` +
	`"zz_unknown_field": {"nested": [1, 2.50, 12345678901234567890], "text": "déjà <&>"}}`

// searchRequest is one request the mock Search server received.
type searchRequest struct {
	Method, Path string
	Query        url.Values
	Body         []byte
}

// useQueryServer points the search requests at a server that answers each
// with doc and records the requests it saw.
func useQueryServer(t *testing.T, doc string) *[]searchRequest {
	t.Helper()
	var seen []searchRequest
	useSearchHandler(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, searchRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Body: body})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, doc)
	})
	return &seen
}

// resetQueryFlags restores the search query flags after the test, since the
// command and its flag values are package state.
func resetQueryFlags(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		queryString, queryDocument, queryFilterPrincipalSets = "", "", ""
		queryLimit, queryOffset = 0, 0
		queryAdvanced, queryBypassVisibleTo = false, false
		QueryCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
		QueryCmd.SetIn(nil)
	})
}

// decodeJSON decodes doc keeping numbers as written.
func decodeJSON(t *testing.T, doc []byte) interface{} {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("invalid JSON %s: %v", doc, err)
	}
	return v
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
			seen := useQueryServer(t, tc.doc)
			out, err := runSearchCmd(t, QueryCmd, "text", testIndexID, "-q", "foo")
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output %q, want %q", out, tc.want)
			}
			if len(*seen) != 1 || (*seen)[0].Method != http.MethodGet || (*seen)[0].Query.Get("q") != "foo" {
				t.Errorf("requests %+v, want one GET with q=foo", *seen)
			}
		})
	}
}

// TestQueryStringRequest checks that -q is a GET of /v1/index/ID/search
// with exactly the query parameters Python's SearchClient.search sends for
// the CLI: limit 10 by default, advanced always (as Python's str(bool)),
// and filter_principal_sets and bypass_visible_to only when set.
func TestQueryStringRequest(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want url.Values
	}{
		{
			"defaults",
			[]string{"-q", "climate data"},
			url.Values{"q": {"climate data"}, "limit": {"10"}, "advanced": {"False"}},
		},
		{
			"all options",
			[]string{"-q", "subject:bio*", "--limit", "5", "--advanced", "--bypass-visible-to", "--filter-principal-sets", "a,b,", "--offset", "20"},
			url.Values{
				"q": {"subject:bio*"}, "limit": {"5"}, "advanced": {"True"}, "offset": {"20"},
				"bypass_visible_to": {"True"}, "filter_principal_sets": {"a,b,"},
			},
		},
		{
			"limit zero and empty principal sets",
			[]string{"--query", "x", "--limit", "0", "--filter-principal-sets", ""},
			url.Values{"q": {"x"}, "limit": {"0"}, "advanced": {"False"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetQueryFlags(t)
			seen := useQueryServer(t, upstreamSearchFixture)
			if _, err := runSearchCmd(t, QueryCmd, "text", append([]string{testIndexID}, tc.args...)...); err != nil {
				t.Fatal(err)
			}
			if len(*seen) != 1 {
				t.Fatalf("got %d requests, want 1", len(*seen))
			}
			req := (*seen)[0]
			if req.Method != http.MethodGet || req.Path != "/index/"+testIndexID+"/search" {
				t.Errorf("request %s %s, want GET /index/%s/search", req.Method, req.Path, testIndexID)
			}
			if !reflect.DeepEqual(req.Query, tc.want) {
				t.Errorf("query %v, want %v", req.Query, tc.want)
			}
			if len(req.Body) != 0 {
				t.Errorf("GET sent a body: %s", req.Body)
			}
		})
	}
}

// TestQueryDocumentRequest checks that --query-document is POSTed to
// /v1/index/ID/search as given, unknown fields and number literals included,
// with the command-line options merged in over the document's values as
// Python merges them.
func TestQueryDocumentRequest(t *testing.T) {
	// asGiven is queryDocumentFixture with the members the options replace.
	asGiven := func(replace string) string {
		doc := strings.TrimSuffix(queryDocumentFixture, "}")
		return doc + replace + "}"
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"as given", nil, queryDocumentFixture},
		{
			// advanced is only ever set to true, so the document's true stays.
			"options merged",
			[]string{"--limit", "7", "--bypass-visible-to", "--filter-principal-sets", "a,b"},
			asGiven(`, "limit": 7, "bypass_visible_to": true, "filter_principal_sets": ["a", "b"]`),
		},
		{
			"empty principal sets and offset",
			[]string{"--filter-principal-sets", "", "--offset", "40", "--advanced"},
			asGiven(`, "filter_principal_sets": [], "offset": 40, "advanced": true`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetQueryFlags(t)
			seen := useQueryServer(t, upstreamSearchFixture)
			args := append([]string{testIndexID, "--query-document", queryDocumentFixture}, tc.args...)
			if _, err := runSearchCmd(t, QueryCmd, "text", args...); err != nil {
				t.Fatal(err)
			}
			if len(*seen) != 1 {
				t.Fatalf("got %d requests, want 1", len(*seen))
			}
			req := (*seen)[0]
			if req.Method != http.MethodPost || req.Path != "/index/"+testIndexID+"/search" {
				t.Errorf("request %s %s, want POST /index/%s/search", req.Method, req.Path, testIndexID)
			}
			if len(req.Query) != 0 {
				t.Errorf("POST sent query parameters %v", req.Query)
			}
			// A JSON object with a repeated key takes its last value, so want
			// is the document with the replaced members.
			if got, want := decodeJSON(t, req.Body), decodeJSON(t, []byte(tc.want)); !reflect.DeepEqual(got, want) {
				t.Errorf("body:\n%s\nwant the same JSON as:\n%s", req.Body, tc.want)
			}
		})
	}
}

// TestQueryDocumentSources checks that --query-document takes a path, a
// file:PATH and - (stdin), as Python's JSONStringOrFile does.
func TestQueryDocumentSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "query.json")
	if err := os.WriteFile(path, []byte(queryDocumentFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{path, "file:" + path, "-"} {
		t.Run(arg, func(t *testing.T) {
			resetQueryFlags(t)
			seen := useQueryServer(t, upstreamSearchFixture)
			QueryCmd.SetIn(strings.NewReader(queryDocumentFixture))
			if _, err := runSearchCmd(t, QueryCmd, "text", testIndexID, "--query-document", arg); err != nil {
				t.Fatal(err)
			}
			if len(*seen) != 1 {
				t.Fatalf("got %d requests, want 1", len(*seen))
			}
			if got, want := decodeJSON(t, (*seen)[0].Body), decodeJSON(t, []byte(queryDocumentFixture)); !reflect.DeepEqual(got, want) {
				t.Errorf("body %s, want %s", (*seen)[0].Body, queryDocumentFixture)
			}
		})
	}
}

// TestQueryJSONPrintsDocument checks that -F json prints the whole response
// document, byte for byte as Python's json.dumps(data, indent=2,
// sort_keys=True), for both the GET and POST forms.
func TestQueryJSONPrintsDocument(t *testing.T) {
	cases := []struct {
		name, doc, want string
		args            []string
	}{
		{"GET, upstream fixture", upstreamSearchFixture, upstreamSearchJSON, []string{"-q", "foo"}},
		{"POST, upstream fixture", upstreamSearchFixture, upstreamSearchJSON, []string{"--query-document", `{"q": "foo"}`}},
		{"facets and unknown fields", facetedSearchFixture, facetedSearchJSON, []string{"-q", "foo"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetQueryFlags(t)
			useQueryServer(t, tc.doc)
			out, err := runSearchCmd(t, QueryCmd, "json", append([]string{testIndexID}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output:\n%s\nwant:\n%s", out, tc.want)
			}
		})
	}
}

// TestQueryValidation checks that bad input is refused before any request.
func TestQueryValidation(t *testing.T) {
	cases := []struct {
		name, want string
		args       []string
	}{
		{"neither", "either '-q' or '--query-document' must be provided", nil},
		{"empty q", "either '-q' or '--query-document' must be provided", []string{"-q", ""}},
		{"both", "-q and --query-document are mutually exclusive", []string{"-q", "x", "--query-document", `{"q": "y"}`}},
		{"array document", "--query-document must be a JSON object", []string{"--query-document", `["q"]`}},
		{"null document", "--query-document must be a JSON object", []string{"--query-document", "null"}},
		{"invalid JSON", "parameter value did not contain valid JSON", []string{"--query-document", `{"q": `}},
		{"missing file", "FileNotFound: no-such-query.json does not exist", []string{"--query-document", "no-such-query.json"}},
		{"empty document", "FileNotFound:  does not exist", []string{"--query-document", ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetQueryFlags(t)
			seen := useQueryServer(t, upstreamSearchFixture)
			_, err := runSearchCmd(t, QueryCmd, "text", append([]string{testIndexID}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want one containing %q", err, tc.want)
			}
			if len(*seen) != 0 {
				t.Errorf("sent %d requests for invalid input", len(*seen))
			}
		})
	}
}
