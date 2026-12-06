// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// rawSeen is one request a raw mock server saw.
type rawSeen struct {
	Method, Path, RawQuery string
	Header                 http.Header
	Body                   string
	HasBody                bool
}

// useRawService points every service subcommand at a mock server whose
// handler is h, with fast retries, and returns the requests it saw.
func useRawService(t *testing.T, h http.HandlerFunc) *[]rawSeen {
	t.Helper()
	var seen []rawSeen
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen = append(seen, rawSeen{
			Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
			Header: r.Header.Clone(), Body: string(raw), HasBody: r.ContentLength > 0 || len(raw) > 0,
		})
		h(w, r)
	}))
	t.Cleanup(srv.Close)

	orig := serviceConfig
	serviceConfig = func(_ context.Context, spec serviceSpec) (*core.Config, error) {
		cfg := testConfig(srv)
		cfg.RetryConfig = &core.RetryConfig{
			MaxRetries: 2, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond,
			BackoffMultiplier: 1, RetryableStatusCodes: []int{http.StatusServiceUnavailable},
		}
		return cfg, nil
	}
	t.Cleanup(func() { serviceConfig = orig })
	return &seen
}

// reply answers with status, Content-Type ctype and body.
func reply(status int, ctype, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if ctype != "" {
			w.Header().Set("Content-Type", ctype)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// setViper sets a viper key for the duration of the test.
func setViper(t *testing.T, key string, value interface{}) {
	t.Helper()
	viper.Set(key, value)
	t.Cleanup(func() { viper.Set(key, nil) })
}

func TestAPIHeadersAndContentTypePrecedence(t *testing.T) {
	seen := useRawService(t, reply(http.StatusOK, "application/json", `{}`))

	if _, err := runAPI(t, "text", "flows", "POST", "/flows",
		"-H", "X-Trace: abc", "--header", "X-Empty:", "-H", "X-Trace: def",
		"--body", `{"title": "t"}`); err != nil {
		t.Fatal(err)
	}
	req := (*seen)[0]
	if req.Header.Get("X-Trace") != "def" || len(req.Header.Values("X-Trace")) != 1 {
		t.Errorf("a repeated header should replace the earlier one, got %q", req.Header.Values("X-Trace"))
	}
	if v, ok := req.Header["X-Empty"]; !ok || v[0] != "" {
		t.Errorf("empty header value not sent: %v", req.Header)
	}
	if ct := req.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("auto Content-Type for a JSON body = %q", ct)
	}
	if req.Body != `{"title": "t"}` {
		t.Errorf("body must be sent as given, got %q", req.Body)
	}

	// An explicit Content-Type header wins over --content-type.
	if _, err := runAPI(t, "text", "flows", "POST", "/flows", "--content-type", "json",
		"-H", "Content-Type: application/octet-stream", "--body", "x"); err != nil {
		t.Fatal(err)
	}
	if ct := (*seen)[1].Header.Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("explicit header should win, got %q", ct)
	}
}

func TestAPIContentTypeDetection(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"auto json", []string{"--body", ` [1, 2] `}, "application/json"},
		{"auto form", []string{"--body", "a=1&b=2\n"}, "application/x-www-form-urlencoded"},
		{"auto multiline text", []string{"--body", "a=1\nb=2"}, ""},
		{"auto plain text", []string{"--body", "hello"}, ""},
		{"auto no body", nil, ""},
		{"json", []string{"--content-type", "json", "--body", "hello"}, "application/json"},
		{"form", []string{"--content-type", "form", "--body", `{}`}, "application/x-www-form-urlencoded"},
		{"text", []string{"--content-type", "text", "--body", `{}`}, "text/plain"},
		{"text without body", []string{"--content-type", "text"}, "text/plain"},
		{"none", []string{"--content-type", "none", "--body", `{}`}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seen := useRawService(t, reply(http.StatusOK, "", ""))
			args := append([]string{"flows", "POST", "/x"}, tc.args...)
			if _, err := runAPI(t, "text", args...); err != nil {
				t.Fatal(err)
			}
			if got := (*seen)[0].Header.Get("Content-Type"); got != tc.want {
				t.Errorf("Content-Type = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAPIBodyFile(t *testing.T) {
	seen := useRawService(t, reply(http.StatusOK, "", ""))
	path := filepath.Join(t.TempDir(), "body.txt")
	if err := os.WriteFile(path, []byte("line one\r\nline two\r"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := runAPI(t, "text", "flows", "PUT", "/x", "--body-file", path); err != nil {
		t.Fatal(err)
	}
	if got := (*seen)[0].Body; got != "line one\nline two\n" {
		t.Errorf("body-file should be read as text with universal newlines, got %q", got)
	}

	// "-" reads stdin.
	cmd := APICmd()
	cmd.SetIn(strings.NewReader("k=v"))
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"flows", "POST", "/x", "--body-file", "-"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if req := (*seen)[1]; req.Body != "k=v" || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		t.Errorf("stdin body: %+v", req)
	}

	// An empty --body still sends a (empty) body; no --body sends none.
	if _, err := runAPI(t, "text", "flows", "POST", "/x", "--body", ""); err != nil {
		t.Fatal(err)
	}
	if req := (*seen)[2]; req.Body != "" || req.Header.Get("Content-Type") != "" {
		t.Errorf("empty body: %+v", req)
	}
}

func TestAPIFlagValidation(t *testing.T) {
	seen := useRawService(t, reply(http.StatusOK, "", ""))
	path := filepath.Join(t.TempDir(), "body.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--body", "{}", "--body-file", path}, "--body and --body-file are mutually exclusive"},
		{[]string{"-H", "NoColon"}, "invalid header param"},
		{[]string{"-Q", "novalue"}, "invalid query param"},
		{[]string{"--content-type", "xml"}, "invalid --content-type"},
		{[]string{"--body-file", filepath.Join(t.TempDir(), "missing")}, "failed to read --body-file"},
		{[]string{"--scope-string", "openid"}, "only supported for confidential-client authorized calls"},
	}
	for _, tc := range cases {
		args := append([]string{"flows", "POST", "/x"}, tc.args...)
		if _, err := runAPI(t, "text", args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: expected an error containing %q, got %v", tc.args, tc.want, err)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("invalid options must not send a request, sent %d", len(*seen))
	}
}

func TestAPIQueryParams(t *testing.T) {
	seen := useRawService(t, reply(http.StatusOK, "", ""))
	if _, err := runAPI(t, "text", "transfer", "GET", "/endpoint_search?a=0",
		"-Q", "filter_fulltext=a=b", "--query-param", "x=1", "-Q", "x=2", "--query", "legacy=yes"); err != nil {
		t.Fatal(err)
	}
	req := (*seen)[0]
	if req.Path != "/v0.10/endpoint_search" {
		t.Errorf("path %q", req.Path)
	}
	if req.RawQuery != "a=0&filter_fulltext=a%3Db&legacy=yes&x=1&x=2" {
		t.Errorf("query %q", req.RawQuery)
	}
}

func TestAPIVersionPrefixNotDoubled(t *testing.T) {
	seen := useRawService(t, reply(http.StatusOK, "", ""))
	cases := []struct{ service, path, want string }{
		{"auth", "/api/identities", "/v2/api/identities"},
		{"auth", "/v2/api/identities", "/v2/api/identities"},
		{"groups", "groups/my_groups", "/v2/groups/my_groups"},
		{"groups", "/v2/groups/my_groups", "/v2/groups/my_groups"},
		{"search", "/index/abc", "/v1/index/abc"},
		{"search", "/v1/index/abc", "/v1/index/abc"},
		{"flows", "/flows", "/flows"},
	}
	for i, tc := range cases {
		if _, err := runAPI(t, "text", tc.service, "GET", tc.path); err != nil {
			t.Fatal(err)
		}
		if got := (*seen)[i].Path; got != tc.want {
			t.Errorf("api %s GET %s sent %q, want %q", tc.service, tc.path, got, tc.want)
		}
	}
}

func TestAPIOutputFormats(t *testing.T) {
	const doc = "{\"b\": 1.50, \"a\": [true, null],\n  \"big\": 12345678901234567890}"
	cases := []struct {
		name, format, ctype, body string
		extra                     []string
		want                      string
	}{
		{"text is the raw body", "text", "application/json", doc, nil, doc + "\n"},
		{"text non-JSON", "text", "text/html", "<p>hi</p>\n", nil, "<p>hi</p>\n\n"},
		{"json pretty-prints sorted", "json", "application/json", doc, nil,
			"{\n  \"a\": [\n    true,\n    null\n  ],\n  \"b\": 1.5,\n  \"big\": 12345678901234567890\n}\n"},
		{"json non-JSON is null", "json", "text/html", "<p>hi</p>", nil, "null\n"},
		{"json empty body is null", "json", "", "", nil, "null\n"},
		{"json trailing garbage is null", "json", "application/json", `{} x`, nil, "null\n"},
		{"unix non-JSON is None", "unix", "text/plain", "hi", nil, "None\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useRawService(t, reply(http.StatusOK, tc.ctype, tc.body))
			out, err := runAPI(t, tc.format, append([]string{"timers", "GET", "/x"}, tc.extra...)...)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Errorf("output:\n%q\nwant:\n%q", out, tc.want)
			}
		})
	}
}

// TestPyFloatRepr checks floats against Python's repr(float), which
// json.dumps uses.
func TestPyFloatRepr(t *testing.T) {
	tenth, fifth := 0.1, 0.2
	cases := map[float64]string{
		0: "0.0", 1.5: "1.5", 2: "2.0", -0.25: "-0.25", 100: "100.0",
		1234567: "1234567.0", 1e15: "1000000000000000.0", 1e16: "1e+16",
		123456789012345678: "1.2345678901234568e+17", 0.0001: "0.0001",
		0.00001: "1e-05", 1.5e-7: "1.5e-07", 1e100: "1e+100", -2.5e300: "-2.5e+300",
		tenth + fifth: "0.30000000000000004",
	}
	for f, want := range cases {
		if got := pyFloatRepr(f); got != want {
			t.Errorf("pyFloatRepr(%v) = %q, want %q", f, got, want)
		}
	}
}

func TestAPIHeadPrintsEmptyLine(t *testing.T) {
	seen := useRawService(t, reply(http.StatusOK, "application/json", `{"ignored": true}`))
	out, err := runAPI(t, "text", "transfer", "head", "/endpoint_search")
	if err != nil {
		t.Fatal(err)
	}
	if (*seen)[0].Method != http.MethodHead || out != "\n" {
		t.Errorf("method %q, output %q", (*seen)[0].Method, out)
	}
}

func TestAPIAllowErrors(t *testing.T) {
	const errBody = `{"code": "NotFound",  "message": "nope"}`
	useRawService(t, reply(http.StatusNotFound, "application/json", errBody))

	// Without --allow-errors the error fails the command (for
	// --map-http-status) and the body is not printed as output.
	out, err := runAPI(t, "text", "groups", "GET", "/groups/x")
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound || strings.Contains(out, errBody) {
		t.Errorf("expected a 404 API error and no response output, got %v, %q", err, out)
	}

	// With it, the raw error body is printed in every format.
	for _, format := range []string{"text", "json"} {
		out, err := runAPI(t, format, "groups", "GET", "/groups/x", "--allow-errors")
		if err != nil {
			t.Fatalf("%s: --allow-errors should succeed: %v", format, err)
		}
		if out != errBody+"\n" {
			t.Errorf("%s: output %q", format, out)
		}
	}
}

func TestAPIVerboseShowsStatusAndHeaders(t *testing.T) {
	useRawService(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Add("X-Multi", "one")
		w.Header().Add("X-Multi", "two")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id": "x"}`)
	})
	setViper(t, "verbose", true)

	out, err := runAPI(t, "text", "flows", "POST", "/flows", "--body", "{}")
	if err != nil {
		t.Fatal(err)
	}
	head, body, found := strings.Cut(out, "\n\n")
	if !found || body != `{"id": "x"}`+"\n" {
		t.Fatalf("expected headers, a blank line and the body, got %q", out)
	}
	lines := strings.Split(head, "\n")
	if lines[0] != "HTTP/1.1 201 Created" {
		t.Errorf("status line %q", lines[0])
	}
	for _, want := range []string{"Content-Type: application/json", "X-Multi: one, two", "Content-Length: 11"} {
		if !strings.Contains(head, "\n"+want) {
			t.Errorf("missing header line %q in\n%s", want, head)
		}
	}

	// --quiet wins over --verbose.
	setViper(t, "quiet", true)
	out, err = runAPI(t, "text", "flows", "POST", "/flows", "--body", "{}")
	if err != nil || out != `{"id": "x"}`+"\n" {
		t.Errorf("--quiet output %q, %v", out, err)
	}
}

func TestAPIRedirectsNotFollowedByDefault(t *testing.T) {
	seen := useRawService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "moved here")
	})

	setViper(t, "verbose", true)
	out, err := runAPI(t, "text", "flows", "GET", "/old")
	if err != nil {
		t.Fatalf("a 3xx response is a success: %v", err)
	}
	if len(*seen) != 1 || !strings.HasPrefix(out, "HTTP/1.1 302 Found\n") || !strings.Contains(out, "Location: /new") {
		t.Errorf("redirect should be returned, not followed: %d requests, output %q", len(*seen), out)
	}

	setViper(t, "verbose", false)
	for _, flag := range []string{"-L", "--allow-redirects", "--location"} {
		before := len(*seen)
		out, err := runAPI(t, "text", "flows", "GET", "/old", flag)
		if err != nil || out != "moved here\n" || len(*seen) != before+2 {
			t.Errorf("%s should follow the redirect: %q, %v", flag, out, err)
		}
	}
}

func TestAPINoRetry(t *testing.T) {
	seen := useRawService(t, reply(http.StatusServiceUnavailable, "", "busy"))

	_, err := runAPI(t, "text", "flows", "GET", "/x")
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected the final 503 as an API error, got %v", err)
	}
	if len(*seen) != 3 {
		t.Errorf("expected 1 request + 2 retries, got %d", len(*seen))
	}

	if _, err := runAPI(t, "text", "flows", "GET", "/x", "--no-retry"); err == nil {
		t.Fatal("expected an error")
	}
	if len(*seen) != 4 {
		t.Errorf("--no-retry should send one request, got %d", len(*seen)-3)
	}
}

func TestAPIJMESPathAppliesToJSON(t *testing.T) {
	useRawService(t, reply(http.StatusOK, "application/json", `{"data": [{"id": "a"}, {"id": "b"}]}`))
	orig := output.JMESPathHook
	output.JMESPathHook = func() string { return "data[].id" }
	t.Cleanup(func() { output.JMESPathHook = orig })

	// --jmespath forces JSON output, as in Python.
	out, err := runAPI(t, "text", "flows", "GET", "/x")
	if err != nil {
		t.Fatal(err)
	}
	if out != "[\n  \"a\",\n  \"b\"\n]\n" {
		t.Errorf("output %q", out)
	}
}
