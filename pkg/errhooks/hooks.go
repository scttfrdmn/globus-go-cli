// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"fmt"
	"strings"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// Exit statuses the hooks use, as in the Python CLI.
const (
	// statusError is the exit status of an error (the hooks' default).
	statusError = 1
	// statusWrongEntityType is wrong_endpoint_type_error_hook's.
	statusWrongEntityType = 3
	// statusFatal is the status of an error the hooks cannot describe.
	statusFatal = 255
)

// chain is the Python CLI's hooks in priority order (exception_handling/
// hooks/__init__.py): first the hooks that filter out conditions (a
// response with no JSON document, then -F json), then authentication and
// session requirements from most specific to most general, the CLI's own
// error types, the services' hooks, and the catch-alls.
var chain = []hook{
	{"null_data_error_handler", matchNullData, runNullData},
	{"json_error_handler", matchJSONOutput, runJSONOutput},
	{"handle_internal_auth_requirements", matchAuthRequirements, runAuthRequirements},
	{"handle_flows_gare", matchFlowsGARE, runFlowsGARE},
	{"consent_required_hook", matchConsentRequired, runConsentRequired},
	{"session_hook", matchSession, runSession},
	{"missing_login_error_hook", matchMissingLogin, runMissingLogin},
	{"wrong_endpoint_type_error_hook", matchWrongEntityType, runWrongEntityType},
	{"authapi_unauthenticated_hook", matchAPICode(classAuth, "UNAUTHORIZED"), runUnauthorized},
	{"invalidrefresh_hook", matchAuthInvalidGrant, runUnauthorized},
	{"authapi_hook", matchAPIClass(classAuth), runAuthAPI},
	{"transfer_unauthenticated_hook", matchAPICode(classTransfer, "ClientError.AuthenticationFailed"), runUnauthorized},
	{"transferapi_hook", matchAPIClass(classTransfer), runTransferAPI},
	{"flows_validation_error_hook", matchFlowsValidation, runFlowsValidation},
	{"flows_error_hook", matchFlowsError, runFlowsError},
	{"searchapi_validationerror_hook", matchAPICode(classSearch, "BadRequest.ValidationError"), runSearchValidation},
	{"searchapi_hook", matchAPIClass(classSearch), runSearchAPI},
	{"globusapi_hook", matchAPI, runGlobusAPI},
	{"globus_error_hook", matchNetwork, runGlobusError},
}

// matchAPI matches any API error (GlobusAPIError).
func matchAPI(_ *hookContext, s *subject) bool { return s.api != nil }

// matchAPIClass matches an API error from the service of class.
func matchAPIClass(class errorClass) func(*hookContext, *subject) bool {
	return func(_ *hookContext, s *subject) bool { return s.api != nil && s.api.class == class }
}

// matchAPICode matches an API error from the service of class with code.
func matchAPICode(class errorClass, code string) func(*hookContext, *subject) bool {
	return func(_ *hookContext, s *subject) bool {
		return s.api != nil && s.api.class == class && s.api.code != nil && *s.api.code == code
	}
}

// matchNullData matches an API error whose response has no JSON document.
func matchNullData(_ *hookContext, s *subject) bool { return s.api != nil && !s.api.hasJSON }

// runNullData is null_data_error_handler.
func runNullData(h *hookContext, s *subject) int {
	h.writeErrorInfo("GlobusAPINullDataError", []field{{name: "error_type", value: string(s.api.class)}})
	return statusError
}

// matchJSONOutput matches any API error when the output format is JSON.
func matchJSONOutput(h *hookContext, s *subject) bool { return s.api != nil && h.json }

// runJSONOutput is json_error_handler: the response document, indented as
// json.dumps(raw_json, indent=2) prints it, in yellow on stderr.
func runJSONOutput(h *hookContext, s *subject) int {
	data, err := output.DumpPython(s.api.raw, output.PyDumpOptions{Indent: true})
	if err != nil {
		data = s.api.raw
	}
	fmt.Fprintln(h.errOut, yellow(h.errOut, string(data)))
	return statusError
}

// matchAuthRequirements matches an AuthRequirementsError.
func matchAuthRequirements(_ *hookContext, s *subject) bool { return s.authReq != nil }

// runAuthRequirements is handle_internal_auth_requirements, on stdout.
func runAuthRequirements(h *hookContext, s *subject) int {
	e := s.authReq
	if e.GARE == nil {
		fmt.Fprintln(h.out, redBold(h.out, "Fatal Error: Unsupported internal auth requirements error!"))
		return statusFatal
	}
	writeGARE(h.out, e.GARE, e.Message)
	if e.Epilog != "" {
		// click.echo("\n* * *\n"), then the epilog, each with a newline.
		fmt.Fprint(h.out, "\n* * *\n\n")
		fmt.Fprintln(h.out, e.Epilog)
	}
	return output.AuthRequirementsExitStatus
}

// matchFlowsGARE matches a Flows error whose document is a Globus Auth
// Requirements Error.
func matchFlowsGARE(_ *hookContext, s *subject) bool {
	return s.api != nil && s.api.class == classFlows && ToGARE(s.api.doc) != nil
}

// runFlowsGARE is handle_flows_gare, on stdout.
func runFlowsGARE(h *hookContext, s *subject) int {
	writeGARE(h.out, ToGARE(s.api.doc), "")
	return output.AuthRequirementsExitStatus
}

// consentScopes returns the required scopes of a ConsentRequired error
// document, as globus-sdk-python's ConsentRequiredInfo reads them: code
// ConsentRequired and a required_scopes list (or a required_scope string).
// It returns nil when there are none.
func consentScopes(doc map[string]interface{}) []string {
	if doc == nil || doc["code"] != "ConsentRequired" {
		return nil
	}
	if scopes, ok := stringList(doc["required_scopes"]); ok {
		return scopes
	}
	if scope, ok := doc["required_scope"].(string); ok {
		return []string{scope}
	}
	return nil
}

// matchConsentRequired matches an API error with ConsentRequired info.
func matchConsentRequired(_ *hookContext, s *subject) bool {
	return s.api != nil && len(consentScopes(s.api.doc)) > 0
}

// runConsentRequired is consent_required_hook, on stdout.
func runConsentRequired(h *hookContext, s *subject) int {
	message := s.api.message()
	text := DefaultConsentReauthMessage + "\nMessage: " + pyOptional(message)
	if message != nil && *message == "Missing required data_access consent" {
		text = "The collection you are trying to access data on requires you to " +
			"grant consent for the Globus CLI to access it."
	}
	writeConsentRequired(h.out, text, consentScopes(s.api.doc))
	return output.AuthRequirementsExitStatus
}

// matchSession matches an API error with an authorization_parameters
// object.
func matchSession(_ *hookContext, s *subject) bool {
	if s.api == nil {
		return false
	}
	_, ok := s.api.doc["authorization_parameters"].(map[string]interface{})
	return ok
}

// runSession is session_hook, on stdout. It reads authorization_parameters
// as globus-sdk-python's AuthorizationParameterInfo does: a value of the
// wrong type is ignored, and session_required_policies may be a
// comma-separated string.
func runSession(h *hookContext, s *subject) int {
	params := s.api.doc["authorization_parameters"].(map[string]interface{})
	message := DefaultSessionReauthMessage
	if m, ok := params["session_message"].(string); ok && m != "" {
		message += "\nmessage: " + m
	}
	identities, _ := stringList(params["session_required_identities"])
	domains, _ := stringList(params["session_required_single_domain"])
	policies, _ := stringList(params["session_required_policies"])
	if p, ok := params["session_required_policies"].(string); ok {
		policies = strings.Split(p, ",")
	}
	writeSessionUpdate(h.out, message, identities, domains, policies, nil)
	return output.AuthRequirementsExitStatus
}

// matchMissingLogin matches a MissingLoginError.
func matchMissingLogin(_ *hookContext, s *subject) bool { return s.login != nil }

// runMissingLogin is missing_login_error_hook, on stderr.
func runMissingLogin(h *hookContext, s *subject) int {
	fmt.Fprintln(h.errOut, yellow(h.errOut, "MissingLoginError: ")+s.login.Message)
	return output.AuthRequirementsExitStatus
}

// matchWrongEntityType matches a WrongEntityTypeError.
func matchWrongEntityType(_ *hookContext, s *subject) bool { return s.wrongType != nil }

// runWrongEntityType is wrong_endpoint_type_error_hook, on stderr.
func runWrongEntityType(h *hookContext, s *subject) int {
	e, w := s.wrongType, h.errOut
	fmt.Fprintln(w, yellow(w, e.ExpectedMessage+"\n"+e.ActualMessage+"\n\n"))
	if e.ShouldUse != "" {
		fmt.Fprintf(w, "Please run the following command instead:\n\n    %s %s\n\n", e.ShouldUse, e.EndpointID)
	} else {
		fmt.Fprintln(w, redBold(w, "This operation is not supported on objects of this type."))
	}
	return statusWrongEntityType
}

// matchAuthInvalidGrant matches an Auth error whose message is
// invalid_grant.
func matchAuthInvalidGrant(_ *hookContext, s *subject) bool {
	if s.api == nil || s.api.class != classAuth {
		return false
	}
	m := s.api.message()
	return m != nil && *m == "invalid_grant"
}

// runUnauthorized is authapi_unauthenticated_hook, invalidrefresh_hook and
// transfer_unauthenticated_hook.
func runUnauthorized(h *hookContext, _ *subject) int {
	writeUnauthorized(h.errOut)
	return statusError
}

// statusCodeMessage are the HTTP status, code and message fields.
func statusCodeMessage(a *apiError) []field {
	return []field{
		{name: "HTTP status", value: a.statusText()},
		{name: "code", value: pyOptional(a.code)},
		{name: "message", value: pyOptional(a.message()), multiline: true},
	}
}

// statusRequestCodeMessage are the HTTP status, request_id, code and
// message fields.
func statusRequestCodeMessage(a *apiError) []field {
	return []field{
		{name: "HTTP status", value: a.statusText()},
		{name: "request_id", value: pyOptional(a.requestID)},
		{name: "code", value: pyOptional(a.code)},
		{name: "message", value: pyOptional(a.message()), multiline: true},
	}
}

// runAuthAPI is authapi_hook.
func runAuthAPI(h *hookContext, s *subject) int {
	h.writeErrorInfo("Auth API Error", statusCodeMessage(s.api))
	return statusError
}

// runTransferAPI is transferapi_hook.
func runTransferAPI(h *hookContext, s *subject) int {
	h.writeErrorInfo("Transfer API Error", statusRequestCodeMessage(s.api))
	return statusError
}

// runGlobusAPI is globusapi_hook, the catch-all for API errors.
func runGlobusAPI(h *hookContext, s *subject) int {
	h.writeErrorInfo("Globus API Error", statusCodeMessage(s.api))
	return statusError
}

// runSearchValidation is searchapi_validationerror_hook: the error's
// fields, then error_data's single "messages" entry as a location and its
// details, or all of "messages" as the details.
func runSearchValidation(h *hookContext, s *subject) int {
	fields := statusRequestCodeMessage(s.api)
	if data, ok := s.api.errorData.(map[string]interface{}); ok {
		messages, present := data["messages"]
		if m, ok := messages.(map[string]interface{}); ok && len(m) == 1 {
			for location, details := range m {
				fields = append(fields,
					field{name: "location", value: location},
					field{name: "details", value: prettyJSON(details, false), multiline: true})
			}
		} else if present && messages != nil {
			fields = append(fields, field{name: "details", value: prettyJSON(messages, false), multiline: true})
		}
	}
	h.writeErrorInfo("Search API Error", fields)
	return statusError
}

// runSearchAPI is searchapi_hook: the error's fields and error_data.
func runSearchAPI(h *hookContext, s *subject) int {
	fields := statusRequestCodeMessage(s.api)
	if s.api.errorData != nil {
		fields = append(fields, field{name: "error_data", value: prettyJSON(s.api.errorData, true)})
	}
	h.writeErrorInfo("Search API Error", fields)
	return statusError
}

// matchNetwork matches a failed request (GlobusError).
func matchNetwork(_ *hookContext, s *subject) bool { return s.network != nil }

// runGlobusError is globus_error_hook.
func runGlobusError(h *hookContext, s *subject) int {
	h.writeErrorInfo("Globus Error", []field{
		{name: "error_type", value: s.network.class},
		{name: "message", value: s.network.message, multiline: true},
	})
	return statusError
}
