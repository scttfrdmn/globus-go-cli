// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/authorizers"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// Service hosts the tests send requests to (see sdkError).
const (
	authHost     = "auth.globus.org"
	transferHost = "transfer.api.globus.org"
	flowsHost    = "flows.globus.org"
	searchHost   = "search.api.globus.org"
	groupsHost   = "groups.api.globus.org"
	timersHost   = "timer.automate.globus.org"
	otherHost    = "example.org"
)

// response is an HTTP error response for sdkError to serve.
type response struct {
	status      int
	contentType string // "" sends no Content-Type
	body        string
}

// jsonResponse is a response with an application/json document.
func jsonResponse(status int, body string) response {
	return response{status: status, contentType: "application/json", body: body}
}

// sdkError returns the error a command gets for a request the SDK sends to
// http://host+path when an httptest server answers it with resp, wrapped
// with context as commands wrap it. The test client dials the server for
// every host, so the error's request names the service as in production.
func sdkError(t *testing.T, host, path string, resp response) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if resp.contentType == "" {
			w.Header()["Content-Type"] = nil // no sniffed type either
		} else {
			w.Header().Set("Content-Type", resp.contentType)
		}
		w.WriteHeader(resp.status)
		_, _ = io.WriteString(w, resp.body)
	}))
	t.Cleanup(srv.Close)
	return requestError(t, host, path, srv.Listener.Addr().String())
}

// requestError sends GET http://host+path to addr with the SDK and returns
// its error, wrapped as a command wraps it.
func requestError(t *testing.T, host, path, addr string) error {
	t.Helper()
	return configError(t, &core.Config{
		BaseURL:     "http://" + host,
		AccessToken: "test-token",
		Scopes:      []string{"test"},
		HTTPClient:  dialing(t, addr),
		RetryConfig: &core.RetryConfig{},
	}, path)
}

// dialing returns an HTTP client that connects to addr for every host.
func dialing(t *testing.T, addr string) *http.Client {
	t.Helper()
	transport := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

// configError sends GET path with an SDK client for cfg and returns its
// error, wrapped as a command wraps it.
func configError(t *testing.T, cfg *core.Config, path string) error {
	t.Helper()
	client, err := core.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	err = client.DoRequest(context.Background(), http.MethodGet, path, nil, nil, nil)
	if err == nil {
		t.Fatal("expected the request to fail")
	}
	return fmt.Errorf("failed to do it: %w", err)
}

// result is what a command printed and returned.
type result struct {
	stdout, stderr string
	err            error
}

// status returns the exit status the result's error asks for, or -1 if it
// is not an *output.ExitStatusError.
func (r result) status() int {
	var statusErr *output.ExitStatusError
	if errors.As(r.err, &statusErr) {
		return statusErr.Status
	}
	return -1
}

// runOpts are how run runs a command.
type runOpts struct {
	format string
	// stdoutTerminal and stderrTerminal simulate terminals.
	stdoutTerminal, stderrTerminal bool
}

// run executes a command whose RunE returns err, with the hooks installed,
// in the given output format.
func run(t *testing.T, format string, err error) result {
	t.Helper()
	return runWith(t, runOpts{format: format}, err)
}

// runWith is run with options.
func runWith(t *testing.T, opts runOpts, err error) result {
	t.Helper()
	viper.Set("format", opts.format)
	t.Cleanup(func() { viper.Set("format", "") })
	var out, errOut bytes.Buffer
	origIsTerminal := isTerminal
	t.Cleanup(func() { isTerminal = origIsTerminal })
	isTerminal = func(w io.Writer) bool {
		return (w == &out && opts.stdoutTerminal) || (w == &errOut && opts.stderrTerminal)
	}
	cmd := &cobra.Command{
		Use:          "cmd",
		SilenceUsage: true,
		RunE:         func(*cobra.Command, []string) error { return err },
	}
	Install(cmd)
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{})
	got := cmd.Execute()
	return result{stdout: out.String(), stderr: errOut.String(), err: got}
}

// hookName returns the name of the hook that handles err, or "".
func hookName(format string, err error) string {
	viper.Set("format", format)
	defer viper.Set("format", "")
	h := &hookContext{out: io.Discard, errOut: io.Discard, json: outputIsJSON()}
	hk, _, ok := h.find(err)
	if !ok {
		return ""
	}
	return hk.name
}

// Error documents shared by the tests. Those named for a globus-sdk-python
// testing fixture (globus_sdk/testing/data) are that fixture's body.
const (
	// transferConsentRequired is Transfer's ConsentRequired for a
	// collection's data_access scope.
	transferConsentRequired = `{"code": "ConsentRequired", "message": "Missing required data_access consent",
	  "request_id": "kK3ul8ch2", "resource": "/v0.10/operation/endpoint/abc/ls",
	  "required_scopes": ["https://auth.globus.org/scopes/abc/data_access"],
	  "authorization_parameters": {"session_message": "Missing required data_access consent",
	    "required_scopes": ["https://auth.globus.org/scopes/abc/data_access"]}}`
	// flowsWebInputPolicyRequired is flows get_web_input's
	// AUTH_POLICY_REQUIRED_RESPONSE (without its web_input_summary).
	flowsWebInputPolicyRequired = `{"error": {"code": "AUTHENTICATION_POLICY_REQUIRED",
	    "detail": "None of the identities in session meet the requirements for the authentication policy associated with this Web Input's flow."},
	  "code": "AuthenticationPolicyRequired",
	  "authorization_parameters": {"session_required_policies": ["6f2c1d7e-3b4a-4a5e-9f0f-8f2a1b7c4d9e"],
	    "session_message": "Globus Flows detected an unsatisfied session policy for this web input."}}`
	// authUnauthorized is auth's UNAUTHORIZED_AUTH_RESPONSE.
	authUnauthorized = `{"errors": [{"status": "401", "id": "8e4f5e3c-1b6c-11ee-9b0c-0242ac120002",
	    "code": "UNAUTHORIZED", "detail": "Call must be authenticated", "title": "Unauthorized"}],
	  "error_description": "Unauthorized", "error": "unauthorized"}`
	// authForbidden is auth's FORBIDDEN_AUTH_RESPONSE.
	authForbidden = `{"errors": [{"status": "403", "id": "9a1b2c3d-1b6c-11ee-9b0c-0242ac120002",
	    "code": "FORBIDDEN", "detail": "Call must be authenticated", "title": "Unauthorized"}],
	  "error_description": "Unauthorized", "error": "unauthorized"}`
	// transferNoTransferItems is transfer submit_transfer's failure.
	transferNoTransferItems = `{"code": "ClientError.BadRequest.NoTransferItems",
	  "message": "A transfer requires at least one item", "request_id": "oUAA6Sq2P", "resource": "/v0.10/transfer"}`
	// flowsCreateInvalidAdmins is flows create_flow's bad_admin_principal_error.
	flowsCreateInvalidAdmins = `{"error": {"code": "UNPROCESSABLE_ENTITY", "detail": [
	    {"loc": ["flow_administrators", 0],
	     "msg": "Unrecognized principal string: \"ae341a98-d274-11e5-b888-dbae3a8ba545\". Allowed principal types in role \"FlowAdministrator\": [<AuthGroupUrn>, <AuthIdentityUrn>]",
	     "type": "value_error"},
	    {"loc": ["flow_administrators", 1],
	     "msg": "Unrecognized principal string: \"4fab4345-6d20-43a0-9a25-16b2e3bbe765\". Allowed principal types in role \"FlowAdministrator\": [<AuthGroupUrn>, <AuthIdentityUrn>]",
	     "type": "value_error"}]},
	  "debug_id": "cf71b1d1-ab7e-48b1-8c54-764201d28ded"}`
)

func TestHookOrder(t *testing.T) {
	timerReqs := &AuthRequirementsError{
		Message: "This timer is missing a necessary consent in order to resume.",
		GARE:    &GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{RequiredScopes: []string{"s"}}},
	}
	for _, tc := range []struct {
		name   string
		format string
		err    error
		want   string
	}{
		{"no JSON document comes first", "json",
			sdkError(t, transferHost, "/v0.10/x", response{status: http.StatusBadGateway, contentType: "text/html", body: "<html></html>"}),
			"null_data_error_handler"},
		{"-F json comes before ConsentRequired", "json",
			sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusForbidden, transferConsentRequired)),
			"json_error_handler"},
		{"ConsentRequired comes before authorization_parameters", "text",
			sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusForbidden, transferConsentRequired)),
			"consent_required_hook"},
		{"a Flows GARE comes before authorization_parameters", "text",
			sdkError(t, flowsHost, "/web_inputs/x", jsonResponse(http.StatusForbidden, flowsWebInputPolicyRequired)),
			"handle_flows_gare"},
		{"the same document from another service is a session requirement", "text",
			sdkError(t, groupsHost, "/v2/groups/x", jsonResponse(http.StatusForbidden, flowsWebInputPolicyRequired)),
			"session_hook"},
		{"authorization_parameters comes before the service hooks", "text",
			sdkError(t, authHost, "/v2/api/x", jsonResponse(http.StatusUnauthorized,
				`{"errors": [{"code": "UNAUTHORIZED"}], "authorization_parameters": {"session_required_mfa": true}}`)),
			"session_hook"},
		{"internal requirements come before their origin's hooks", "text",
			&AuthRequirementsError{GARE: timerReqs.GARE,
				Origin: sdkError(t, flowsHost, "/flows/x", jsonResponse(http.StatusForbidden, flowsWebInputPolicyRequired))},
			"handle_internal_auth_requirements"},
		{"but -F json handles the origin", "json",
			&AuthRequirementsError{GARE: timerReqs.GARE,
				Origin: sdkError(t, flowsHost, "/flows/x", jsonResponse(http.StatusForbidden, flowsWebInputPolicyRequired))},
			"json_error_handler"},
		{"internal requirements", "json", timerReqs, "handle_internal_auth_requirements"},
		{"missing login, also with -F json", "json", fmt.Errorf("x: %w", NewMissingLoginError("m", "globus login")), "missing_login_error_hook"},
		{"a missing login an authorizer found", "text", fmt.Errorf("x: %w", &core.NetworkError{Operation: "get_auth_header",
			Err: NewMissingLoginError("Missing login for Globus Transfer.", "globus login")}), "missing_login_error_hook"},
		{"wrong entity type", "text", &WrongEntityTypeError{}, "wrong_endpoint_type_error_hook"},
		{"Auth UNAUTHORIZED", "text", sdkError(t, authHost, "/v2/oauth2/userinfo", jsonResponse(http.StatusUnauthorized, authUnauthorized)), "authapi_unauthenticated_hook"},
		{"Auth invalid_grant", "text", sdkError(t, authHost, "/v2/oauth2/token", jsonResponse(http.StatusBadRequest, `{"errors": [{"detail": "invalid_grant"}]}`)), "invalidrefresh_hook"},
		{"other Auth errors", "text", sdkError(t, authHost, "/v2/oauth2/userinfo", jsonResponse(http.StatusForbidden, authForbidden)), "authapi_hook"},
		{"Transfer AuthenticationFailed", "text", sdkError(t, transferHost, "/v0.10/task_list", jsonResponse(http.StatusUnauthorized,
			`{"code": "ClientError.AuthenticationFailed", "message": "No credentials supplied", "request_id": "r"}`)), "transfer_unauthenticated_hook"},
		{"other Transfer errors", "text", sdkError(t, transferHost, "/v0.10/transfer", jsonResponse(http.StatusBadRequest, transferNoTransferItems)), "transferapi_hook"},
		{"Flows UNPROCESSABLE_ENTITY", "text", sdkError(t, flowsHost, "/flows", jsonResponse(http.StatusUnprocessableEntity, flowsCreateInvalidAdmins)), "flows_validation_error_hook"},
		{"other Flows errors", "text", sdkError(t, flowsHost, "/flows/x/run", jsonResponse(http.StatusForbidden,
			`{"error": {"code": "MISSING_SCOPE", "detail": "This action requires the following scope: frobulate[demuddle]"}}`)), "flows_error_hook"},
		{"a Flows error without a detail", "text", sdkError(t, flowsHost, "/flows/x", jsonResponse(http.StatusNotFound, `{"error": {"code": "NOT_FOUND"}}`)), "globusapi_hook"},
		{"Search ValidationError", "text", sdkError(t, searchHost, "/v1/index/x/search", jsonResponse(http.StatusBadRequest,
			`{"code": "BadRequest.ValidationError", "message": "Invalid", "request_id": "r"}`)), "searchapi_validationerror_hook"},
		{"other Search errors", "text", sdkError(t, searchHost, "/v1/index", jsonResponse(http.StatusConflict,
			`{"code": "Conflict.LimitExceeded", "message": "Role limit exceeded", "request_id": "r"}`)), "searchapi_hook"},
		{"other services", "text", sdkError(t, groupsHost, "/v2/groups/x", jsonResponse(http.StatusNotFound, `{"code": "NOT_FOUND"}`)), "globusapi_hook"},
		{"failed requests", "text", &core.NetworkError{Err: &url.Error{Op: "Get", URL: "http://x", Err: &net.OpError{Op: "dial", Err: errors.New("refused")}}}, "globus_error_hook"},
		{"other network errors", "text", &core.NetworkError{Operation: "check_context", Err: context.DeadlineExceeded}, ""},
		{"plain errors", "text", errors.New("boom"), ""},
		{"API errors without a response", "text", fmt.Errorf("x: %w", &core.APIError{StatusCode: 400, Message: "authorizer: token refresh returned HTTP 400"}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hookName(tc.format, tc.err); got != tc.want {
				t.Errorf("handled by %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnhandledErrorsAreReturnedAsIs(t *testing.T) {
	for _, err := range []error{
		errors.New("boom"),
		fmt.Errorf("x: %w", &core.APIError{StatusCode: 400, Message: "authorizer: token refresh returned HTTP 400"}),
		&core.NetworkError{Operation: "check_context", Message: "context cancelled or expired", Err: context.Canceled},
	} {
		r := run(t, "text", err)
		if r.err != err || r.stdout != "" || r.stderr != "Error: "+err.Error()+"\n" {
			t.Errorf("%v: got %#v, stdout %q, stderr %q", err, r.err, r.stdout, r.stderr)
		}
	}
	// An error the hooks reported (Handle's result) passes through again.
	reported := &output.ExitStatusError{Status: 4, Err: NewMissingLoginError("m", "c")}
	if r := run(t, "text", reported); r.err != reported || r.stderr != "Error: "+reported.Error()+"\n" {
		t.Errorf("reported error: got %#v, stderr %q", r.err, r.stderr)
	}
	if Handle(&cobra.Command{}, nil) != nil {
		t.Error("Handle(nil) should be nil")
	}
}

func TestInstallTwicePrintsOnce(t *testing.T) {
	viper.Set("format", "text")
	defer viper.Set("format", "")
	var out, errOut bytes.Buffer
	cmd := &cobra.Command{Use: "cmd", RunE: func(*cobra.Command, []string) error {
		return NewMissingLoginError("Missing login for Globus Transfer.", "globus login")
	}}
	child := &cobra.Command{Use: "child", RunE: cmd.RunE}
	cmd.AddCommand(child)
	Install(Install(cmd))
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"child"})
	err := cmd.Execute()
	if n := strings.Count(errOut.String(), "MissingLoginError: "); n != 1 {
		t.Errorf("printed %d times:\n%s", n, errOut.String())
	}
	if r := (result{err: err}); r.status() != output.AuthRequirementsExitStatus {
		t.Errorf("status %d", r.status())
	}
}

// TestMapHTTPStatusReach checks which error the hooks report with, so that
// --map-http-status (exitCodeFor in cmd) maps an API error's status as
// Python does: for API errors, including an AuthRequirementsError's origin
// when a hook handles the origin, but not for the CLI's own errors.
func TestMapHTTPStatusReach(t *testing.T) {
	origin := sdkError(t, flowsHost, "/flows/x", jsonResponse(http.StatusForbidden, flowsWebInputPolicyRequired))
	reqs := &AuthRequirementsError{Origin: origin, GARE: ToGARE(map[string]interface{}{"code": "C", "authorization_parameters": map[string]interface{}{}})}
	for _, tc := range []struct {
		name      string
		format    string
		err       error
		reachable bool
	}{
		{"API error", "text", origin, true},
		{"internal requirements", "text", reqs, false},
		{"internal requirements, origin handled", "json", reqs, true},
		{"missing login", "text", NewMissingLoginError("m", "c"), false},
	} {
		r := run(t, tc.format, tc.err)
		var apiErr *core.APIError
		if got := errors.As(r.err, &apiErr); got != tc.reachable {
			t.Errorf("%s: API error reachable %v, want %v (%#v)", tc.name, got, tc.reachable, r.err)
		}
	}
}

// refreshError returns the error a command gets for a Transfer request whose
// access token must be refreshed, when Globus Auth's token endpoint
// (http://auth.globus.org/v2/oauth2/token, served by an httptest server)
// answers the refresh with resp. core.Client reports it as a NetworkError
// (get_auth_header) wrapping the token endpoint's APIError.
func refreshError(t *testing.T, resp response) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != authHost || r.URL.Path != "/v2/oauth2/token" {
			t.Errorf("unexpected request %s %s%s", r.Method, r.Host, r.URL.Path)
		}
		w.Header().Set("Content-Type", resp.contentType)
		w.WriteHeader(resp.status)
		_, _ = io.WriteString(w, resp.body)
	}))
	t.Cleanup(srv.Close)
	httpClient := dialing(t, srv.Listener.Addr().String())
	err := configError(t, &core.Config{
		BaseURL: "http://" + transferHost,
		Authorizer: authorizers.NewRefreshTokenAuthorizer("refresh-token", "client-id", "",
			authorizers.WithAuthBaseURL("http://"+authHost), authorizers.WithHTTPClient(httpClient)),
		Scopes:      []string{"test"},
		HTTPClient:  httpClient,
		RetryConfig: &core.RetryConfig{},
	}, "/v0.10/task_list")
	var netErr *core.NetworkError
	if !errors.As(err, &netErr) || netErr.Operation != "get_auth_header" {
		t.Fatalf("not an authorizer failure: %#v", err)
	}
	return err
}

// TestFailedRefreshReachesTheAuthHooks checks that a refresh the token
// endpoint refuses is handled as the AuthAPIError Python's authorizer
// raises, with the status --map-http-status maps.
func TestFailedRefreshReachesTheAuthHooks(t *testing.T) {
	// A message of invalid_grant is invalidrefresh_hook's.
	invalid := refreshError(t, jsonResponse(http.StatusBadRequest, `{"errors": [{"detail": "invalid_grant"}], "error": "invalid_grant"}`))
	if got := hookName("text", invalid); got != "invalidrefresh_hook" {
		t.Errorf("handled by %q", got)
	}
	r := run(t, "text", invalid)
	check(t, r, want{stderr: unauthorizedText, status: 1})
	var apiErr *core.APIError
	if !errors.As(r.err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
		t.Errorf("the token endpoint's error is not reachable: %#v", r.err)
	}

	// globus-sdk-python's invalid_grant fixture, {"error": "invalid_grant"},
	// has no code or message for Python (core.APIError's Code falls back to
	// "error", Python's does not), so authapi_hook prints None for both.
	fixture := refreshError(t, jsonResponse(http.StatusUnauthorized, `{"error": "invalid_grant"}`))
	check(t, run(t, "text", fixture), want{
		stderr: "Globus CLI Error: An Auth API Error Occurred.\n" +
			"HTTP status:      401\n" +
			"code:             None\n" +
			"message:          None\n",
		status: 1,
	})
	check(t, run(t, "json", fixture), want{stderr: "{\n  \"error\": \"invalid_grant\"\n}\n", status: 1})
}

// TestRetriedServerErrorReachesTheHooks checks that a retryable status that
// lasts through the last attempt is handled as that response's API error.
func TestRetriedServerErrorReachesTheHooks(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code": "ServiceUnavailable", "message": "Try again later", "request_id": "r503"}`)
	}))
	t.Cleanup(srv.Close)
	err := configError(t, &core.Config{
		BaseURL:     "http://" + transferHost,
		AccessToken: "test-token",
		Scopes:      []string{"test"},
		HTTPClient:  dialing(t, srv.Listener.Addr().String()),
		RetryConfig: &core.RetryConfig{
			MaxRetries: 2, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond,
			BackoffMultiplier: 1, RetryableStatusCodes: []int{http.StatusServiceUnavailable},
		},
	}, "/v0.10/task_list")
	if n := attempts.Load(); n != 3 {
		t.Errorf("%d attempts, want 3", n)
	}
	check(t, run(t, "text", err), want{
		stderr: "Globus CLI Error: A Transfer API Error Occurred.\n" +
			"HTTP status:      503\n" +
			"request_id:       r503\n" +
			"code:             ServiceUnavailable\n" +
			"message:          Try again later\n",
		status: 1,
	})
}
