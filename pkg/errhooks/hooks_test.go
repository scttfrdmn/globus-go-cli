// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"net/http"
	"strings"
	"testing"
)

// want is the output and exit status a test expects.
type want struct {
	stdout, stderr string
	status         int
}

// check fails unless r printed and returned w.
func check(t *testing.T, r result, w want) {
	t.Helper()
	if r.stdout != w.stdout {
		t.Errorf("stdout:\n got  %q\n want %q", r.stdout, w.stdout)
	}
	if r.stderr != w.stderr {
		t.Errorf("stderr:\n got  %q\n want %q", r.stderr, w.stderr)
	}
	if r.status() != w.status {
		t.Errorf("exit status %d, want %d (%#v)", r.status(), w.status, r.err)
	}
}

// unauthorizedText is emit_unauthorized_message's output.
const unauthorizedText = "MissingLoginError: No Authentication provided.\nPlease run:\n\n    globus login\n\nto ensure that you are logged in.\n"

func TestNullDataHook(t *testing.T) {
	html := sdkError(t, transferHost, "/v0.10/x", response{status: http.StatusBadGateway, contentType: "text/html", body: "<html>Bad Gateway</html>"})
	check(t, run(t, "text", html), want{
		stderr: "Globus CLI Error: A GlobusAPINullDataError Occurred.\nerror_type:       TransferAPIError\n",
		status: 1,
	})
	// write_error_info prints JSON for -F json.
	check(t, run(t, "json", html), want{
		stderr: "{\n  \"error_name\": \"GlobusAPINullDataError\",\n  \"error_type\": \"TransferAPIError\"\n}\n",
		status: 1,
	})
	// A JSON body without a JSON Content-Type, or a JSON Content-Type
	// without a JSON body, has no document either.
	for _, resp := range []response{
		{status: http.StatusBadRequest, body: `{"code": "BadRequest", "message": "m"}`},
		{status: http.StatusBadRequest, contentType: "text/plain", body: `{"code": "BadRequest", "message": "m"}`},
		{status: http.StatusBadRequest, contentType: "application/json", body: "not json"},
		{status: http.StatusBadRequest, contentType: "application/json", body: ""},
	} {
		r := run(t, "text", sdkError(t, searchHost, "/v1/x", resp))
		check(t, r, want{stderr: "Globus CLI Error: A GlobusAPINullDataError Occurred.\nerror_type:       SearchAPIError\n", status: 1})
	}
	// The error class follows the service.
	for host, class := range map[string]string{
		authHost: "AuthAPIError", flowsHost: "FlowsAPIError", groupsHost: "GroupsAPIError",
		timersHost: "TimersAPIError", "compute.api.globus.org": "ComputeAPIError", otherHost: "GlobusAPIError",
	} {
		r := run(t, "text", sdkError(t, host, "/v2/x", response{status: http.StatusInternalServerError}))
		if !strings.HasSuffix(r.stderr, "error_type:       "+class+"\n") {
			t.Errorf("%s: %q", host, r.stderr)
		}
	}
	r := run(t, "text", sdkError(t, "g-abc.data.globus.org", "/api/collections", response{status: http.StatusInternalServerError}))
	if !strings.HasSuffix(r.stderr, "error_type:       GCSAPIError\n") {
		t.Errorf("GCS: %q", r.stderr)
	}
}

func TestJSONOutputHook(t *testing.T) {
	// Python prints json.dumps(raw_json, indent=2): the document's key order,
	// ASCII only, numbers as Python prints them.
	body := `{"error": {"detail": "x", "code": "C"}, "debug_id": "d", "n": 1.50, "u": "é", "e": [], "o": {}}`
	r := run(t, "json", sdkError(t, flowsHost, "/flows", jsonResponse(http.StatusBadRequest, body)))
	check(t, r, want{
		stderr: "{\n" +
			"  \"error\": {\n" +
			"    \"detail\": \"x\",\n" +
			"    \"code\": \"C\"\n" +
			"  },\n" +
			"  \"debug_id\": \"d\",\n" +
			"  \"n\": 1.5,\n" +
			"  \"u\": \"\\u00e9\",\n" +
			"  \"e\": [],\n" +
			"  \"o\": {}\n" +
			"}\n",
		status: 1,
	})
	// A document with a "message" (which core.APIError takes as its Message)
	// keeps its key order too, for every service.
	unsorted := `{"resource": "/x", "request_id": "r", "message": "m", "code": "C"}`
	for _, tc := range []struct{ host, path string }{
		{transferHost, "/v0.10/transfer"},
		{searchHost, "/v1/index/x/search"},
		{"g-abc.data.globus.org", "/api/collections"},
	} {
		r = run(t, "json", sdkError(t, tc.host, tc.path, jsonResponse(http.StatusBadRequest, unsorted)))
		check(t, r, want{
			stderr: "{\n" +
				"  \"resource\": \"/x\",\n" +
				"  \"request_id\": \"r\",\n" +
				"  \"message\": \"m\",\n" +
				"  \"code\": \"C\"\n" +
				"}\n",
			status: 1,
		})
	}
	// A document that is not an object prints too.
	r = run(t, "json", sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusBadRequest, `[1, "a"]`)))
	check(t, r, want{stderr: "[\n  1,\n  \"a\"\n]\n", status: 1})
	// In yellow on a terminal.
	r = runWith(t, runOpts{format: "json", stderrTerminal: true}, sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusBadRequest, `{}`)))
	check(t, r, want{stderr: "\x1b[33m{}\x1b[0m\n", status: 1})
}

func TestAuthRequirementsHook(t *testing.T) {
	g := &GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{
		SessionRequiredIdentities: []string{"id1"}, RequiredScopes: []string{"s1"},
	}}
	err := &AuthRequirementsError{
		Message: "This timer has additional authentication requirements that must be met in order to resume.",
		GARE:    g,
		Epilog:  "After updating your session, resume the timer with:\n\n    globus timer resume --skip-inactive-reason-check TIMER_ID\n",
	}
	check(t, run(t, "text", err), want{
		stdout: "This timer has additional authentication requirements that must be met in order to resume.\n" +
			"\nPlease run:\n\n    globus session update id1 --scope 's1'\n\nto re-authenticate with the required identities.\n" +
			"\n* * *\n\n" +
			"After updating your session, resume the timer with:\n\n    globus timer resume --skip-inactive-reason-check TIMER_ID\n\n",
		status: 4,
	})
	// Consent only, with the default message.
	consent := &AuthRequirementsError{GARE: &GARE{AuthorizationParameters: AuthorizationParameters{RequiredScopes: []string{"s1", "s2"}}}}
	check(t, run(t, "text", consent), want{
		stdout: DefaultConsentReauthMessage + "\n\nPlease run:\n\n  globus session consent 's1' 's2'\n\nto login with the required scopes.\n",
		status: 4,
	})
	// No requirements: nothing to suggest.
	check(t, run(t, "text", &AuthRequirementsError{GARE: &GARE{}}), want{status: 4})
	// No GARE at all: a fatal error, bold red on a terminal.
	check(t, runWith(t, runOpts{format: "text", stdoutTerminal: true}, &AuthRequirementsError{}), want{
		stdout: "\x1b[31m\x1b[1mFatal Error: Unsupported internal auth requirements error!\x1b[0m\n",
		status: 255,
	})
}

func TestFlowsGAREHook(t *testing.T) {
	// globus-sdk-python's web input fixture: the GARE's policy, with the
	// default message (unlike session_hook, which adds session_message).
	r := run(t, "text", sdkError(t, flowsHost, "/web_inputs/x", jsonResponse(http.StatusForbidden, flowsWebInputPolicyRequired)))
	check(t, r, want{
		stdout: DefaultSessionReauthMessage + "\n\nPlease run:\n\n" +
			"    globus session update --policy '6f2c1d7e-3b4a-4a5e-9f0f-8f2a1b7c4d9e'\n\n" +
			"to re-authenticate with the required identities.\n",
		status: 4,
	})
	// Required scopes go with the session update.
	r = run(t, "text", sdkError(t, flowsHost, "/runs/x", jsonResponse(http.StatusForbidden,
		`{"error": {"code": "X", "detail": "d"}, "code": "AuthorizationRequired",
		  "authorization_parameters": {"session_required_identities": ["id1", "id2"], "required_scopes": ["s1", "s2"]}}`)))
	check(t, r, want{
		stdout: DefaultSessionReauthMessage + "\n\nPlease run:\n\n" +
			"    globus session update id1 id2 --scope 's1' --scope 's2'\n\n" +
			"to re-authenticate with the required identities.\n",
		status: 4,
	})
	// A legacy ConsentRequired document is a GARE too, with the default
	// consent message (consent_required_hook would add "Message: ...").
	r = run(t, "text", sdkError(t, flowsHost, "/flows/x/run", jsonResponse(http.StatusForbidden,
		`{"code": "ConsentRequired", "required_scopes": ["s1"]}`)))
	check(t, r, want{
		stdout: DefaultConsentReauthMessage + "\n\nPlease run:\n\n  globus session consent 's1'\n\nto login with the required scopes.\n",
		status: 4,
	})
}

func TestConsentRequiredHook(t *testing.T) {
	// The data_access message gets its own text.
	r := run(t, "text", sdkError(t, transferHost, "/v0.10/operation/endpoint/abc/ls", jsonResponse(http.StatusForbidden, transferConsentRequired)))
	check(t, r, want{
		stdout: "The collection you are trying to access data on requires you to grant consent for the Globus CLI to access it.\n" +
			"\nPlease run:\n\n  globus session consent 'https://auth.globus.org/scopes/abc/data_access'\n\nto login with the required scopes.\n",
		status: 4,
	})
	// Others show the message; a required_scope string counts too.
	r = run(t, "text", sdkError(t, groupsHost, "/v2/x", jsonResponse(http.StatusForbidden,
		`{"code": "ConsentRequired", "message": "Need more", "required_scope": "s1"}`)))
	check(t, r, want{
		stdout: DefaultConsentReauthMessage + "\nMessage: Need more\n\nPlease run:\n\n  globus session consent 's1'\n\nto login with the required scopes.\n",
		status: 4,
	})
	r = run(t, "text", sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusForbidden,
		`{"code": "ConsentRequired", "required_scopes": ["s1", "s2"]}`)))
	check(t, r, want{
		stdout: DefaultConsentReauthMessage + "\nMessage: None\n\nPlease run:\n\n  globus session consent 's1' 's2'\n\nto login with the required scopes.\n",
		status: 4,
	})
	// Without scopes it is not ConsentRequired info.
	if got := hookName("text", sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusForbidden,
		`{"code": "ConsentRequired", "message": "m", "required_scopes": [], "required_scope": "s1"}`))); got != "transferapi_hook" {
		t.Errorf("empty required_scopes handled by %s", got)
	}
}

func TestSessionHook(t *testing.T) {
	const reauth = DefaultSessionReauthMessage + "\n"
	for _, tc := range []struct {
		name, params, want string
	}{
		{"identities", `{"session_required_identities": ["id1", "id2"], "session_required_single_domain": ["example.edu"]}`,
			reauth + "\nPlease run:\n\n    globus session update id1 id2\n\nto re-authenticate with the required identities.\n"},
		{"domains", `{"session_required_identities": [], "session_required_single_domain": ["example.edu", "example.org"]}`,
			reauth + "\nPlease run:\n\n    globus session update example.edu example.org\n\nto re-authenticate with the required identities.\n"},
		{"policy list", `{"session_required_policies": ["p1", "p2"]}`,
			reauth + "\nPlease run:\n\n    globus session update --policy 'p1,p2'\n\nto re-authenticate with the required identities.\n"},
		{"policy string", `{"session_required_policies": "p1,p2", "session_message": "Policy!"}`,
			reauth + "message: Policy!\n\nPlease run:\n\n    globus session update --policy 'p1,p2'\n\nto re-authenticate with the required identities.\n"},
		{"nothing required", `{"session_required_mfa": true, "session_message": ""}`,
			reauth + "\nPlease use \"globus session update\" to re-authenticate with specific identities.\n"},
		{"wrong types", `{"session_required_identities": "id1", "session_message": 7, "session_required_single_domain": ["example.edu", 1]}`,
			reauth + "\nPlease use \"globus session update\" to re-authenticate with specific identities.\n"},
		// session_hook leaves required_scopes out.
		{"scopes", `{"required_scopes": ["s1"], "session_required_identities": ["id1"]}`,
			reauth + "\nPlease run:\n\n    globus session update id1\n\nto re-authenticate with the required identities.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"code": "permission_denied", "message": "m", "authorization_parameters": ` + tc.params + `}`
			r := run(t, "text", sdkError(t, transferHost, "/v0.10/x", jsonResponse(http.StatusForbidden, body)))
			check(t, r, want{stdout: tc.want, status: 4})
		})
	}
}

func TestMissingLoginHook(t *testing.T) {
	err := NewMissingLoginError("Missing login for Globus Transfer.", "globus login")
	for _, format := range []string{"text", "json"} {
		check(t, run(t, format, err), want{
			stderr: "MissingLoginError: Missing login for Globus Transfer.\nPlease run:\n\n  globus login\n\n",
			status: 4,
		})
	}
	check(t, runWith(t, runOpts{format: "text", stderrTerminal: true}, err), want{
		stderr: "\x1b[33mMissingLoginError: \x1b[0mMissing login for Globus Transfer.\nPlease run:\n\n  globus login\n\n",
		status: 4,
	})
}

func TestWrongEntityTypeHook(t *testing.T) {
	err := &WrongEntityTypeError{
		EndpointID:      "abc",
		ExpectedMessage: "Expected abc to be a collection ID.",
		ActualMessage:   "Instead, found it was of type 'Globus Connect Server v5 Endpoint'.",
		ShouldUse:       "globus endpoint show",
	}
	check(t, run(t, "text", err), want{
		stderr: "Expected abc to be a collection ID.\nInstead, found it was of type 'Globus Connect Server v5 Endpoint'.\n\n\n" +
			"Please run the following command instead:\n\n    globus endpoint show abc\n\n",
		status: 3,
	})
	err.ShouldUse = ""
	check(t, runWith(t, runOpts{format: "text", stderrTerminal: true}, err), want{
		stderr: "\x1b[33mExpected abc to be a collection ID.\nInstead, found it was of type 'Globus Connect Server v5 Endpoint'.\n\n\x1b[0m\n" +
			"\x1b[31m\x1b[1mThis operation is not supported on objects of this type.\x1b[0m\n",
		status: 3,
	})
}

func TestAuthHooks(t *testing.T) {
	r := run(t, "text", sdkError(t, authHost, "/v2/oauth2/userinfo", jsonResponse(http.StatusUnauthorized, authUnauthorized)))
	check(t, r, want{stderr: unauthorizedText, status: 1})
	r = run(t, "text", sdkError(t, authHost, "/v2/oauth2/token", jsonResponse(http.StatusBadRequest, `{"errors": [{"detail": "invalid_grant"}]}`)))
	check(t, r, want{stderr: unauthorizedText, status: 1})
	r = run(t, "text", sdkError(t, authHost, "/v2/oauth2/userinfo", jsonResponse(http.StatusForbidden, authForbidden)))
	check(t, r, want{
		stderr: "Globus CLI Error: An Auth API Error Occurred.\n" +
			"HTTP status:      403\n" +
			"code:             FORBIDDEN\n" +
			"message:          Call must be authenticated\n",
		status: 1,
	})
	// Colours on a terminal.
	r = runWith(t, runOpts{format: "text", stderrTerminal: true}, sdkError(t, authHost, "/v2/oauth2/userinfo", jsonResponse(http.StatusUnauthorized, authUnauthorized)))
	check(t, r, want{stderr: "\x1b[33mMissingLoginError: \x1b[0m" + strings.TrimPrefix(unauthorizedText, "MissingLoginError: "), status: 1})
}

func TestTransferHooks(t *testing.T) {
	r := run(t, "text", sdkError(t, transferHost, "/v0.10/task_list", jsonResponse(http.StatusUnauthorized,
		`{"code": "ClientError.AuthenticationFailed", "message": "No credentials supplied", "request_id": "r"}`)))
	check(t, r, want{stderr: unauthorizedText, status: 1})

	noItems := sdkError(t, transferHost, "/v0.10/transfer", jsonResponse(http.StatusBadRequest, transferNoTransferItems))
	check(t, run(t, "text", noItems), want{
		stderr: "Globus CLI Error: A Transfer API Error Occurred.\n" +
			"HTTP status:      400\n" +
			"request_id:       oUAA6Sq2P\n" +
			"code:             ClientError.BadRequest.NoTransferItems\n" +
			"message:          A transfer requires at least one item\n",
		status: 1,
	})
	check(t, runWith(t, runOpts{format: "text", stderrTerminal: true}, noItems), want{
		stderr: "Globus CLI Error: A \x1b[31m\x1b[1mTransfer API Error\x1b[0m Occurred.\n" +
			"\x1b[33mHTTP status:      400\n" +
			"request_id:       oUAA6Sq2P\n" +
			"code:             ClientError.BadRequest.NoTransferItems\n" +
			"message:          A transfer requires at least one item\x1b[0m\n",
		status: 1,
	})

	// A multiline message (transfer operation_stat's not_found, shortened)
	// is indented under its name.
	r = run(t, "text", sdkError(t, transferHost, "/v0.10/operation/endpoint/abc/stat", jsonResponse(http.StatusNotFound,
		`{"code": "NotFound", "message": "Path not found, Error (list)\nEndpoint: Globus Tutorial Collection 1 (abc)\nMessage: No such file or directory\n",
		  "request_id": "aaabbbccc", "resource": "/v0.10/operation/endpoint/abc/stat"}`)))
	check(t, r, want{
		stderr: "Globus CLI Error: A Transfer API Error Occurred.\n" +
			"HTTP status:      404\n" +
			"request_id:       aaabbbccc\n" +
			"code:             NotFound\n" +
			"message:\n" +
			"                  Path not found, Error (list)\n" +
			"                  Endpoint: Globus Tutorial Collection 1 (abc)\n" +
			"                  Message: No such file or directory\n" +
			"                  \n",
		status: 1,
	})
}

func TestFlowsHooks(t *testing.T) {
	head := func(status, code string) string {
		return "Globus CLI Error: A Flows API Error Occurred.\n" +
			"HTTP status:      " + status + "\n" +
			"code:             " + code + "\n"
	}
	const pad = "                  "
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"validation errors (create_flow fixture)", http.StatusUnprocessableEntity, flowsCreateInvalidAdmins,
			head("422", "UNPROCESSABLE_ENTITY") +
				"message:          2 validation errors\n" +
				"errors:\n" +
				pad + `$.flow_administrators[0]: Unrecognized principal string: "ae341a98-d274-11e5-b888-dbae3a8ba545". Allowed principal types in role "FlowAdministrator": [<AuthGroupUrn>, <AuthIdentityUrn>]` + "\n" +
				pad + `$.flow_administrators[1]: Unrecognized principal string: "4fab4345-6d20-43a0-9a25-16b2e3bbe765". Allowed principal types in role "FlowAdministrator": [<AuthGroupUrn>, <AuthIdentityUrn>]` + "\n"},
		{"one validation error with a message (validate_flow fixture)", http.StatusUnprocessableEntity,
			`{"error": {"code": "UNPROCESSABLE_ENTITY", "detail": [{"loc": ["definition", "States", "Step1"],
			  "msg": "A state of type 'Action' must be defined as either terminal (\"End\": true) or transitional (\"Next\": \"NextStateId\")",
			  "type": "value_error"}],
			  "message": "1 validation error in body. $.definition.States.Step1: A state of type 'Action' must be defined as either terminal (\"End\": true) or transitional (\"Next\": \"NextStateId\")"},
			  "debug_id": "41267e70-6788-4316-8b67-df7160166466"}`,
			head("422", "UNPROCESSABLE_ENTITY") +
				`message:          1 validation error in body. $.definition.States.Step1: A state of type 'Action' must be defined as either terminal ("End": true) or transitional ("Next": "NextStateId")` + "\n"},
		{"validation errors without loc fall back to the SDK message", http.StatusUnprocessableEntity,
			`{"error": {"code": "UNPROCESSABLE_ENTITY", "detail": [{"msg": "a"}, {"msg": "b"}]}}`,
			head("422", "UNPROCESSABLE_ENTITY") + "message:          a; b\n"},
		{"a detail string (run_flow fixture)", http.StatusForbidden,
			`{"error": {"code": "MISSING_SCOPE", "detail": "This action requires the following scope: frobulate[demuddle]"}}`,
			head("403", "MISSING_SCOPE") + "detail:           This action requires the following scope: frobulate[demuddle]\n"},
		{"a long detail string is wrapped", http.StatusBadRequest,
			`{"error": {"code": "BAD_REQUEST", "message": "Bad flow", "detail": "This flow definition is invalid because the state machine-like structure references a non-existent state named StepTwo; well-known problems include mis-typed names and co-dependent states."}}`,
			head("400", "BAD_REQUEST") + "message:          Bad flow\n" +
				"detail:\n" +
				pad + "This flow definition is invalid because the state machine-like structure\n" +
				pad + "references a non-existent state named StepTwo; well-known problems include mis-\n" +
				pad + "typed names and co-dependent states.\n"},
		{"one pydantic detail", http.StatusBadRequest,
			`{"error": {"code": "BAD_REQUEST", "detail": [{"loc": ["a", 0, "b.c"], "msg": "bad", "type": "value_error"}]}}`,
			head("400", "BAD_REQUEST") + "detail:           value_error $.a[0]['b.c']: bad\n"},
		{"pydantic details", http.StatusBadRequest,
			`{"error": {"code": "BAD_REQUEST", "detail": [{"loc": ["a", 0, "b.c"], "msg": "bad", "type": "value_error"}, {"loc": ["it's"], "msg": "worse"}]}}`,
			head("400", "BAD_REQUEST") + "detail:           2 errors\n" +
				"errors:\n" +
				pad + "value_error $.a[0]['b.c']: bad\n" +
				pad + `$['it\'s']: worse` + "\n"},
		{"other details as JSON", http.StatusBadRequest,
			`{"error": {"code": "BAD_REQUEST", "detail": [{"b": 1, "a": "x"}, "s"]}}`,
			head("400", "BAD_REQUEST") + "detail:\n" + pad + `{"a":"x","b":1}` + "\n" + pad + `"s"` + "\n"},
		{"a null detail", http.StatusBadRequest,
			`{"error": {"code": "BAD_REQUEST", "detail": null, "message": "m"}}`,
			head("400", "BAD_REQUEST") + "message:          m\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := run(t, "text", sdkError(t, flowsHost, "/flows", jsonResponse(tc.status, tc.body)))
			check(t, r, want{stderr: tc.want, status: 1})
		})
	}
}

func TestSearchHooks(t *testing.T) {
	// search create_index's trial_limit fixture.
	r := run(t, "text", sdkError(t, searchHost, "/v1/index", jsonResponse(http.StatusConflict,
		`{"@datatype": "GError", "request_id": "38186e960f3a64c9d530d48ba2271285", "status": 409,
		  "error_data": {"cause": "When creating an index, an 'owner' role is created automatically. If this would exceed ownership limits, this error is raised instead.",
		    "constraint": "Cannot create more ownership roles on trial indices than the limit (3)"},
		  "@version": "2017-09-01", "message": "Role limit exceeded", "code": "Conflict.LimitExceeded"}`)))
	check(t, r, want{
		stderr: "Globus CLI Error: A Search API Error Occurred.\n" +
			"HTTP status:      409\n" +
			"request_id:       38186e960f3a64c9d530d48ba2271285\n" +
			"code:             Conflict.LimitExceeded\n" +
			"message:          Role limit exceeded\n" +
			`error_data:       {"cause":"When creating an index, an 'owner' role is created automatically. If this would exceed ownership limits, this error is raised instead.","constraint":"Cannot create more ownership roles on trial indices than the limit (3)"}` + "\n",
		status: 1,
	})

	head := "Globus CLI Error: A Search API Error Occurred.\n" +
		"HTTP status:      400\n" +
		"request_id:       r1\n" +
		"code:             BadRequest.ValidationError\n" +
		"message:          Invalid request\n"
	r = run(t, "text", sdkError(t, searchHost, "/v1/index/x/search", jsonResponse(http.StatusBadRequest,
		`{"code": "BadRequest.ValidationError", "message": "Invalid request", "request_id": "r1",
		  "error_data": {"messages": {"json": {"q": ["Missing data for required field."]}}}}`)))
	check(t, r, want{
		stderr: head + "location:         json\n" +
			"details:\n" +
			"                  {\n" +
			"                    \"q\": [\n" +
			"                      \"Missing data for required field.\"\n" +
			"                    ]\n" +
			"                  }\n",
		status: 1,
	})
	r = run(t, "text", sdkError(t, searchHost, "/v1/index/x/search", jsonResponse(http.StatusBadRequest,
		`{"code": "BadRequest.ValidationError", "message": "Invalid request", "request_id": "r1",
		  "error_data": {"messages": {"json": "a", "query": "b"}}}`)))
	check(t, r, want{
		stderr: head + "details:\n" +
			"                  {\n" +
			"                    \"json\": \"a\",\n" +
			"                    \"query\": \"b\"\n" +
			"                  }\n",
		status: 1,
	})
}

func TestGlobusAPIHook(t *testing.T) {
	for _, tc := range []struct {
		name string
		host string
		resp response
		want string
	}{
		{"Groups", groupsHost, jsonResponse(http.StatusNotFound, `{"code": "group_not_found", "detail": "Group not found", "title": "Not Found"}`),
			"HTTP status:      404\ncode:             group_not_found\nmessage:          Group not found\n"},
		// timer create_job's validation fixture: TimersAPIError messages.
		{"Timers", timersHost, jsonResponse(http.StatusUnprocessableEntity,
			`{"detail": [{"loc": ["body", "start"], "msg": "field required", "type": "value_error.missing"},
			  {"loc": ["body", "callback_url"], "msg": "field required", "type": "value_error.missing"}]}`),
			"HTTP status:      422\ncode:             None\nmessage:          field required: body.start; field required: body.callback_url\n"},
		{"JSON:API", groupsHost, response{status: http.StatusBadRequest, contentType: "application/vnd.api+json",
			body: `{"errors": [{"code": "A", "detail": "d1"}, {"code": "A", "title": "t2"}]}`},
			"HTTP status:      400\ncode:             A\nmessage:          d1; t2\n"},
		{"no code or message", otherHost, jsonResponse(http.StatusTeapot, `{"errors": [{"code": "A"}, {"code": "B"}]}`),
			"HTTP status:      418\ncode:             None\nmessage:          None\n"},
		// A Flows error with no detail would fail in Python.
		{"Flows without a detail", flowsHost, jsonResponse(http.StatusNotFound, `{"error": {"code": "NOT_FOUND", "message": "m"}}`),
			"HTTP status:      404\ncode:             NOT_FOUND\nmessage:          None\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := run(t, "text", sdkError(t, tc.host, "/v2/x", tc.resp))
			check(t, r, want{stderr: "Globus CLI Error: A Globus API Error Occurred.\n" + tc.want, status: 1})
		})
	}
}
