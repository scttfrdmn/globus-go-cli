// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/search"
)

const (
	testIndexID = "6fd1dbd3-2c1b-4f6a-9a77-8f0f3c2e5b10"
	testTaskID  = "2b6e2e4f-6e1c-4d0e-8c8e-4c5f1b9b2a77"
	// Search task-submit response for POST /v1/index/{id}/delete_by_query.
	deleteByQueryResponse = `{"acknowledged": true, "task_id": "` + testTaskID + `"}`
)

// dbqRequest records one call the mock Search server received.
type dbqRequest struct {
	Method, Path string
	Body         map[string]interface{}
}

// useMockSearch points getClient at a server that answers every request with
// deleteByQueryResponse and records the requests it saw.
func useMockSearch(t *testing.T) *[]dbqRequest {
	t.Helper()
	var seen []dbqRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := dbqRequest{Method: r.Method, Path: r.URL.Path}
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req.Body); err != nil {
				t.Errorf("request body is not JSON: %s", raw)
			}
		}
		seen = append(seen, req)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, deleteByQueryResponse)
	}))
	t.Cleanup(srv.Close)
	orig := getClient
	getClient = func(ctx context.Context) (*search.Client, error) {
		return search.NewClient(ctx, &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}})
	}
	t.Cleanup(func() { getClient = orig })
	return &seen
}

// runDeleteByQuery executes `delete-by-query ARGS...` in the given format.
func runDeleteByQuery(t *testing.T, format string, args ...string) (string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	cmd := DeleteByQueryCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestDeleteByQueryQueryString(t *testing.T) {
	seen := useMockSearch(t)
	out, err := runDeleteByQuery(t, "text", testIndexID, "-q", "subject:old-*", "--advanced")
	if err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 1 {
		t.Fatalf("expected 1 request, got %d", len(*seen))
	}
	req := (*seen)[0]
	if req.Method != http.MethodPost || req.Path != "/index/"+testIndexID+"/delete_by_query" {
		t.Errorf("unexpected request %s %s", req.Method, req.Path)
	}
	if req.Body["q"] != "subject:old-*" || req.Body["advanced"] != true || len(req.Body) != 2 {
		t.Errorf("unexpected body %v", req.Body)
	}
	want := "Message: delete-by-query task successfully submitted\nTask ID: " + testTaskID + "\n"
	if out != want {
		t.Errorf("text output = %q, want %q", out, want)
	}
}

func TestDeleteByQueryDocumentFileAndJSON(t *testing.T) {
	seen := useMockSearch(t)
	path := filepath.Join(t.TempDir(), "query.json")
	doc := `{"q": "*", "filters": [{"type": "match_any", "field_name": "project", "values": ["retired"]}]}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := runDeleteByQuery(t, "json", testIndexID, "--query-document", path)
	if err != nil {
		t.Fatal(err)
	}
	body := (*seen)[0].Body
	filters, _ := body["filters"].([]interface{})
	if body["q"] != "*" || len(filters) != 1 {
		t.Errorf("query document not sent as given: %v", body)
	}
	if _, ok := body["advanced"]; ok {
		t.Errorf("advanced must not be sent unless --advanced: %v", body)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if resp["task_id"] != testTaskID || resp["acknowledged"] != true {
		t.Errorf("unexpected JSON output %v", resp)
	}
}

func TestDeleteByQueryValidation(t *testing.T) {
	seen := useMockSearch(t)
	cases := map[string][]string{
		"no query":       {testIndexID},
		"both":           {testIndexID, "-q", "x", "--query-document", `{"q":"y"}`},
		"non-object doc": {testIndexID, "--query-document", `["not", "an", "object"]`},
		"no index":       {"-q", "x"},
	}
	for name, args := range cases {
		if _, err := runDeleteByQuery(t, "text", args...); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("no request expected for invalid input, got %d", len(*seen))
	}
}
