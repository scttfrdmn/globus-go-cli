// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/transfer"
)

func TestTransferPath(t *testing.T) {
	cases := map[string]string{
		"/endpoint_search":        "/v0.10/endpoint_search",
		"endpoint/abc":            "/v0.10/endpoint/abc",
		"/v0.10/task_list":        "/v0.10/task_list",
		"/v2/tunnels":             "/v2/tunnels",
		"v2/stream_access_points": "/v2/stream_access_points",
		"/v2":                     "/v2",
		"/v20/not-a-version":      "/v0.10/v20/not-a-version",
		"/v0.100/not-a-version":   "/v0.10/v0.100/not-a-version",
	}
	for in, want := range cases {
		if got := transferPath(in); got != want {
			t.Errorf("transferPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestTimersNaming mirrors the Python CLI, where "api timers" is the listed
// command and "api timer" is a hidden spelling of it.
func TestTimersNaming(t *testing.T) {
	cmd := APICmd()
	for _, name := range []string{"timers", "timer"} {
		c, _, err := cmd.Find([]string{name})
		if err != nil || c.Name() != "timers" {
			t.Errorf("'api %s' should resolve to 'api timers', got %v, %v", name, c, err)
		}
	}
	for _, c := range cmd.Commands() {
		if c.Name() == "timer" {
			t.Error("'api timer' must be an alias, not a separate command")
		}
	}
}

// recorded is one request a mock server saw.
type recorded struct {
	Method, Path, RawQuery, Auth string
	Body                         map[string]interface{}
}

// mockServer starts a TLS server answering every request with status and body,
// recording the requests it saw.
func mockServer(t *testing.T, status int, body string) (*httptest.Server, *[]recorded) {
	t.Helper()
	var seen []recorded
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := recorded{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &rec.Body); err != nil {
				t.Errorf("request body is not JSON: %s", raw)
			}
		}
		seen = append(seen, rec)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

// testConfig is a static-token config whose HTTP client trusts srv's TLS cert.
func testConfig(srv *httptest.Server) *core.Config {
	return &core.Config{BaseURL: srv.URL, AccessToken: "test-token", Scopes: []string{"test"}, HTTPClient: srv.Client()}
}

// runAPI executes `api ARGS...` in the given output format and returns stdout.
func runAPI(t *testing.T, format string, args ...string) (string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	cmd := APICmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

const (
	gcsEndpointID = "4d4d0a0e-7b8c-4ad2-9b2f-3f8e1e1c2a10"
	// Transfer GET /v0.10/endpoint/{id} for a GCSv5 endpoint (abridged).
	gcsEndpointDocTemplate = `{"DATA_TYPE": "endpoint", "id": "` + gcsEndpointID + `",
	  "display_name": "Example GCSv5 Endpoint", "entity_type": "GCSv5_endpoint",
	  "gcs_version": "5.4.80", "gcs_manager_url": "MANAGER_URL"}`
	// GCS Manager GET /api/storage_gateways (result#1.0.0 envelope).
	storageGatewaysDoc = `{"DATA_TYPE": "result#1.0.0", "code": "success", "http_response_code": 200,
	  "has_next_page": false, "detail": "success",
	  "data": [{"DATA_TYPE": "storage_gateway#1.2.0", "id": "a3b2c1d0-5e6f-4a7b-8c9d-0e1f2a3b4c5d",
	    "display_name": "POSIX Gateway", "connector_id": "145812c8-decc-41f1-83cf-bb2a85a2a70b"}]}`
)

// useMockGCS wires getTransferClient and gcsConfig to mock Transfer and GCS
// Manager servers and returns the GCS Manager's request log.
func useMockGCS(t *testing.T, managerURL func(gcsURL string) string, gcsStatus int, gcsBody string) (*[]recorded, *[]recorded) {
	t.Helper()
	gcsSrv, gcsSeen := mockServer(t, gcsStatus, gcsBody)
	tSrv, tSeen := mockServer(t, http.StatusOK, strings.Replace(gcsEndpointDocTemplate, "MANAGER_URL", managerURL(gcsSrv.URL), 1))

	origT, origG := getTransferClient, gcsConfig
	getTransferClient = func(ctx context.Context) (*transfer.Client, error) {
		return transfer.NewClient(ctx, testConfig(tSrv))
	}
	var consentFor []string
	gcsConfig = func(ctx context.Context, endpointID string) (*core.Config, error) {
		consentFor = append(consentFor, endpointID)
		cfg := testConfig(gcsSrv)
		cfg.BaseURL = "" // the command must set it from the manager URL
		return cfg, nil
	}
	t.Cleanup(func() {
		getTransferClient, gcsConfig = origT, origG
		for _, id := range consentFor {
			if id != gcsEndpointID {
				t.Errorf("consent requested for %q, want the endpoint ID", id)
			}
		}
	})
	return tSeen, gcsSeen
}

func TestAPIGCSResolvesManagerAndSendsRequest(t *testing.T) {
	tSeen, gcsSeen := useMockGCS(t, func(u string) string { return u + "/" }, http.StatusOK, storageGatewaysDoc)

	out, err := runAPI(t, "text", "gcs", gcsEndpointID, "get", "/storage_gateways?include=private_policies", "--query", "page_size=10")
	if err != nil {
		t.Fatal(err)
	}
	if len(*tSeen) != 1 || (*tSeen)[0].Path != "/v0.10/endpoint/"+gcsEndpointID {
		t.Fatalf("expected an endpoint lookup, got %+v", *tSeen)
	}
	if len(*gcsSeen) != 1 {
		t.Fatalf("expected 1 GCS request, got %d", len(*gcsSeen))
	}
	req := (*gcsSeen)[0]
	if req.Method != http.MethodGet || req.Path != "/api/storage_gateways" || req.Auth != "Bearer test-token" {
		t.Errorf("unexpected GCS request %+v", req)
	}
	if !strings.Contains(req.RawQuery, "include=private_policies") || !strings.Contains(req.RawQuery, "page_size=10") {
		t.Errorf("query params not forwarded: %q", req.RawQuery)
	}

	// Text output is the JSON response document.
	var doc map[string]interface{}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("text output is not the JSON response: %v\n%s", err, out)
	}
	data, _ := doc["data"].([]interface{})
	if doc["DATA_TYPE"] != "result#1.0.0" || len(data) != 1 || data[0].(map[string]interface{})["display_name"] != "POSIX Gateway" {
		t.Errorf("unexpected output document: %s", out)
	}
}

func TestAPIGCSPostBodyJSONOutput(t *testing.T) {
	_, gcsSeen := useMockGCS(t, func(u string) string { return u }, http.StatusOK,
		`{"DATA_TYPE": "result#1.0.0", "code": "success", "data": [{"DATA_TYPE": "role#1.0.0", "id": "r-1", "role": "administrator"}]}`)

	out, err := runAPI(t, "json", "gcs", gcsEndpointID, "POST", "roles",
		"--body", `{"DATA_TYPE": "role#1.0.0", "role": "administrator", "principal": "urn:globus:auth:identity:ae2a1750-d274-11e5-b867-e3b7d1e8fa3d"}`)
	if err != nil {
		t.Fatal(err)
	}
	req := (*gcsSeen)[0]
	if req.Method != http.MethodPost || req.Path != "/api/roles" || req.Body["role"] != "administrator" {
		t.Errorf("unexpected GCS request %+v", req)
	}
	if !strings.Contains(out, `"role": "administrator"`) {
		t.Errorf("unexpected output %s", out)
	}
}

func TestAPIGCSRejectsNonGCSEndpoint(t *testing.T) {
	_, gcsSeen := useMockGCS(t, func(string) string { return "" }, http.StatusOK, "{}")
	_, err := runAPI(t, "text", "gcs", gcsEndpointID, "GET", "/info")
	if err == nil || !strings.Contains(err.Error(), "not a Globus Connect Server v5 endpoint") {
		t.Errorf("expected a non-GCSv5 error, got %v", err)
	}
	if len(*gcsSeen) != 0 {
		t.Error("no GCS request expected")
	}
}

func TestAPIGCSErrorStatusPropagates(t *testing.T) {
	useMockGCS(t, func(u string) string { return u }, http.StatusNotFound,
		`{"DATA_TYPE": "result#1.0.0", "code": "not_found", "http_response_code": 404, "detail": "No such storage gateway"}`)
	_, err := runAPI(t, "text", "gcs", gcsEndpointID, "GET", "/storage_gateways/missing")
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
		t.Errorf("expected a 404 API error (for --map-http-status), got %v", err)
	}
}

func TestAPIMethodAndArgValidation(t *testing.T) {
	useMockGCS(t, func(u string) string { return u }, http.StatusOK, "{}")
	orig := serviceConfig
	serviceConfig = func(context.Context, serviceSpec) (*core.Config, error) {
		t.Error("no request expected")
		return nil, nil
	}
	t.Cleanup(func() { serviceConfig = orig })

	for _, args := range [][]string{
		{"gcs", gcsEndpointID, "OPTIONS", "/info"},
		{"gcs", "GET", "/info"},
		{"transfer", "FETCH", "/endpoint_search"},
	} {
		if _, err := runAPI(t, "text", args...); err == nil {
			t.Errorf("%v: expected a usage error", args)
		}
	}
}

func TestAPIServiceCommandUsesBaseURLAndPrintsJSON(t *testing.T) {
	srv, seen := mockServer(t, http.StatusOK, `{"timers": [{"job_id": "j-1", "name": "nightly sync", "status": "loaded"}]}`)
	orig := serviceConfig
	var gotSpec string
	serviceConfig = func(_ context.Context, spec serviceSpec) (*core.Config, error) {
		gotSpec = spec.name
		return testConfig(srv), nil
	}
	t.Cleanup(func() { serviceConfig = orig })

	out, err := runAPI(t, "text", "timer", "GET", "/v2/timer")
	if err != nil {
		t.Fatal(err)
	}
	if gotSpec != "timers" || (*seen)[0].Path != "/v2/timer" {
		t.Errorf("spec %q, request %+v", gotSpec, *seen)
	}
	if !strings.Contains(out, `"name": "nightly sync"`) {
		t.Errorf("text output should be the JSON response, got %q", out)
	}
}
