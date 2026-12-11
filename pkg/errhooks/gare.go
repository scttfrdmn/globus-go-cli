// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import "strings"

// AuthorizationParameters are the authorization_parameters of a GARE
// (globus-sdk-python's GlobusAuthorizationParameters). A nil list, and a nil
// SessionRequiredMFA or Prompt, is a parameter that is absent or null.
type AuthorizationParameters struct {
	SessionMessage              string
	SessionRequiredIdentities   []string
	SessionRequiredPolicies     []string
	SessionRequiredSingleDomain []string
	SessionRequiredMFA          *bool
	RequiredScopes              []string
	Prompt                      *string
}

// OtherRequirements returns the names of the parameters that are set (not
// null) other than required_scopes and session_message, which is not a
// requirement: the keys of GlobusAuthorizationParameters.to_dict() less
// those two, in its field order. The Python CLI's resume commands call
// these a GARE's unhandled requirements.
func (p AuthorizationParameters) OtherRequirements() []string {
	var names []string
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"session_required_identities", p.SessionRequiredIdentities != nil},
		{"session_required_policies", p.SessionRequiredPolicies != nil},
		{"session_required_single_domain", p.SessionRequiredSingleDomain != nil},
		{"session_required_mfa", p.SessionRequiredMFA != nil},
		{"prompt", p.Prompt != nil},
	} {
		if f.set {
			names = append(names, f.name)
		}
	}
	return names
}

// GARE is a Globus Auth Requirements Error: an error code and the
// authorization parameters that would satisfy the request.
type GARE struct {
	Code                    string
	AuthorizationParameters AuthorizationParameters
}

// ToGARE parses doc as a Globus Auth Requirements Error, as
// globus-sdk-python's gare.to_gare does for a dict: a GARE (a string code
// and authorization_parameters), or one of the legacy forms it accepts (an
// authorization_parameters error, Transfer's and the action providers'
// ConsentRequired, Auth's dependent_consent_required). It returns nil if doc
// is none of them.
func ToGARE(doc map[string]interface{}) *GARE {
	if doc == nil {
		return nil
	}
	for _, parse := range []func(map[string]interface{}) (*GARE, bool){
		parseGARE,
		parseLegacyAuthorizationParameters,
		parseLegacyConsentRequiredTransfer,
		parseLegacyConsentRequiredAP,
		parseLegacyDependentConsentRequired,
	} {
		if g, ok := parse(doc); ok {
			return g
		}
	}
	return nil
}

// APIErrorGARE is globus-sdk-python's gare.to_gare for a GlobusAPIError:
// for the API error err stands for, as the hooks read err (see Handle), the
// Globus Auth Requirements Error its response document is (see ToGARE) or,
// failing that, the first of its error subdocuments that is one. isAPIError
// reports whether err stands for an API error at all; gare is nil if it
// does not, or if neither the document nor a subdocument is a GARE. Each
// call parses a new GARE, which the caller may change.
func APIErrorGARE(err error) (gare *GARE, isAPIError bool) {
	if err == nil {
		return nil, false
	}
	s := newSubject(err)
	if s.api == nil {
		return nil, false
	}
	if g := ToGARE(s.api.doc); g != nil {
		return g, true
	}
	for _, d := range s.api.errors {
		if g := ToGARE(d.raw); g != nil {
			return g, true
		}
	}
	return nil, true
}

// parseGARE is GARE.from_dict: code a string, and authorization_parameters
// an object whose fields have the GlobusAuthorizationParameters types.
func parseGARE(doc map[string]interface{}) (*GARE, bool) {
	code, ok := doc["code"].(string)
	if !ok {
		return nil, false
	}
	params, ok := doc["authorization_parameters"].(map[string]interface{})
	if !ok {
		return nil, false
	}
	var p AuthorizationParameters
	var okMsg, okIDs, okPolicies, okDomains, okMFA, okScopes, okPrompt bool
	p.SessionMessage, okMsg = optString(params["session_message"])
	p.SessionRequiredIdentities, okIDs = optStringList(params["session_required_identities"])
	p.SessionRequiredPolicies, okPolicies = optStringList(params["session_required_policies"])
	p.SessionRequiredSingleDomain, okDomains = optStringList(params["session_required_single_domain"])
	p.SessionRequiredMFA, okMFA = optBool(params["session_required_mfa"])
	p.RequiredScopes, okScopes = optStringList(params["required_scopes"])
	p.Prompt, okPrompt = optStringPtr(params["prompt"])
	if !okMsg || !okIDs || !okPolicies || !okDomains || !okMFA || !okScopes || !okPrompt {
		return nil, false
	}
	return &GARE{Code: code, AuthorizationParameters: p}, true
}

// parseLegacyAuthorizationParameters is LegacyAuthorizationParametersError:
// authorization_parameters whose policies and domains may be comma-separated
// strings, prompt "login" or null, and a code defaulting to
// "AuthorizationRequired". Its required_scopes are not kept, as in Python.
func parseLegacyAuthorizationParameters(doc map[string]interface{}) (*GARE, bool) {
	code := "AuthorizationRequired"
	if pyTruthy(doc["code"]) {
		s, ok := doc["code"].(string)
		if !ok {
			return nil, false
		}
		code = s
	}
	params, ok := doc["authorization_parameters"].(map[string]interface{})
	if !ok {
		return nil, false
	}
	var p AuthorizationParameters
	var okMsg, okIDs, okPolicies, okDomains, okMFA bool
	p.SessionMessage, okMsg = optString(params["session_message"])
	p.SessionRequiredIdentities, okIDs = optStringList(params["session_required_identities"])
	p.SessionRequiredPolicies, okPolicies = optStringListOrCommaSeparated(params["session_required_policies"])
	p.SessionRequiredSingleDomain, okDomains = optStringListOrCommaSeparated(params["session_required_single_domain"])
	p.SessionRequiredMFA, okMFA = optBool(params["session_required_mfa"])
	okPrompt := params["prompt"] == nil
	if prompt := params["prompt"]; prompt == "login" {
		login := "login"
		p.Prompt, okPrompt = &login, true
	}
	if !okMsg || !okIDs || !okPolicies || !okDomains || !okMFA || !okPrompt {
		return nil, false
	}
	return &GARE{Code: code, AuthorizationParameters: p}, true
}

// parseLegacyConsentRequiredTransfer is LegacyConsentRequiredTransferError:
// code ConsentRequired with a required_scopes list; the message is the
// session message.
func parseLegacyConsentRequiredTransfer(doc map[string]interface{}) (*GARE, bool) {
	if doc["code"] != "ConsentRequired" {
		return nil, false
	}
	scopes, ok := stringList(doc["required_scopes"])
	if !ok {
		return nil, false
	}
	message, ok := optString(doc["message"])
	if !ok {
		return nil, false
	}
	return &GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{
		RequiredScopes: scopes, SessionMessage: message,
	}}, true
}

// parseLegacyConsentRequiredAP is LegacyConsentRequiredAPError: code
// ConsentRequired with a required_scope string; the description is the
// session message.
func parseLegacyConsentRequiredAP(doc map[string]interface{}) (*GARE, bool) {
	if doc["code"] != "ConsentRequired" {
		return nil, false
	}
	scope, ok := doc["required_scope"].(string)
	if !ok {
		return nil, false
	}
	message, ok := optString(doc["description"])
	if !ok {
		return nil, false
	}
	return &GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{
		RequiredScopes: []string{scope}, SessionMessage: message,
	}}, true
}

// parseLegacyDependentConsentRequired is
// LegacyDependentConsentRequiredAuthError: Auth's error
// "dependent_consent_required", whose first error lists the
// unapproved_scopes.
func parseLegacyDependentConsentRequired(doc map[string]interface{}) (*GARE, bool) {
	if doc["error"] != "dependent_consent_required" {
		return nil, false
	}
	errs, ok := doc["errors"].([]interface{})
	if !ok || len(errs) == 0 {
		return nil, false
	}
	first, ok := errs[0].(map[string]interface{})
	if !ok {
		return nil, false
	}
	scopes := []string{}
	if v, present := first["unapproved_scopes"]; present {
		if scopes, ok = stringList(v); !ok {
			return nil, false
		}
	}
	return &GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{RequiredScopes: scopes}}, true
}

// optString is validators.opt_str: v must be a string or null.
func optString(v interface{}) (string, bool) {
	if v == nil {
		return "", true
	}
	s, ok := v.(string)
	return s, ok
}

// optStringPtr is validators.opt_str, keeping null (nil) apart from "".
func optStringPtr(v interface{}) (*string, bool) {
	if v == nil {
		return nil, true
	}
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	return &s, true
}

// optStringList is validators.opt_str_list: v must be a list of strings or
// null.
func optStringList(v interface{}) ([]string, bool) {
	if v == nil {
		return nil, true
	}
	return stringList(v)
}

// optStringListOrCommaSeparated is validators.opt_str_list_or_commasep: v
// must be a list of strings, a comma-separated string, or null.
func optStringListOrCommaSeparated(v interface{}) ([]string, bool) {
	if s, ok := v.(string); ok {
		return strings.Split(s, ","), true
	}
	return optStringList(v)
}

// optBool is validators.opt_bool: v must be a boolean or null (nil).
func optBool(v interface{}) (*bool, bool) {
	if v == nil {
		return nil, true
	}
	b, ok := v.(bool)
	if !ok {
		return nil, false
	}
	return &b, true
}

// pyTruthy is Python's bool() of a json.loads value.
func pyTruthy(v interface{}) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case []interface{}:
		return len(v) > 0
	case map[string]interface{}:
		return len(v) > 0
	}
	return true
}
