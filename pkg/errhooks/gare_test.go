// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestToGARE(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  string
		want *GARE
	}{
		{"GARE", `{"code": "AuthenticationPolicyRequired", "authorization_parameters": {"session_required_policies": ["p"],
		  "session_message": "m", "required_scopes": ["s"], "prompt": "none", "session_required_mfa": false}}`,
			&GARE{Code: "AuthenticationPolicyRequired", AuthorizationParameters: AuthorizationParameters{
				SessionMessage: "m", SessionRequiredPolicies: []string{"p"}, RequiredScopes: []string{"s"},
				SessionRequiredMFA: ptr(false), Prompt: ptr("none")}}},
		// A comma-separated policy string is only the legacy form, which
		// keeps no required_scopes.
		{"legacy authorization parameters", `{"code": "X", "authorization_parameters": {"session_required_policies": "a,b",
		  "session_required_single_domain": "example.edu", "required_scopes": ["s"], "prompt": "login"}}`,
			&GARE{Code: "X", AuthorizationParameters: AuthorizationParameters{
				SessionRequiredPolicies: []string{"a", "b"}, SessionRequiredSingleDomain: []string{"example.edu"}, Prompt: ptr("login")}}},
		{"legacy default code", `{"authorization_parameters": {"session_required_identities": ["id1"]}}`,
			&GARE{Code: "AuthorizationRequired", AuthorizationParameters: AuthorizationParameters{SessionRequiredIdentities: []string{"id1"}}}},
		{"Transfer ConsentRequired", `{"code": "ConsentRequired", "required_scopes": ["s1", "s2"], "message": "m"}`,
			&GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{SessionMessage: "m", RequiredScopes: []string{"s1", "s2"}}}},
		{"action provider ConsentRequired", `{"code": "ConsentRequired", "required_scope": "s1", "description": "d"}`,
			&GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{SessionMessage: "d", RequiredScopes: []string{"s1"}}}},
		{"Auth dependent_consent_required", `{"error": "dependent_consent_required", "errors": [{"unapproved_scopes": ["s1"]}]}`,
			&GARE{Code: "ConsentRequired", AuthorizationParameters: AuthorizationParameters{RequiredScopes: []string{"s1"}}}},
		{"not a GARE", `{"code": "Other", "message": "m"}`, nil},
		{"non-string code", `{"code": 5, "authorization_parameters": {}}`, nil},
		{"wrong field type", `{"code": "X", "authorization_parameters": {"session_required_mfa": "yes"}}`, nil},
		{"legacy prompt", `{"code": "X", "authorization_parameters": {"session_required_policies": "a", "prompt": "none"}}`, nil},
		{"ConsentRequired without scopes", `{"code": "ConsentRequired", "required_scopes": [1]}`, nil},
		{"dependent consent without errors", `{"error": "dependent_consent_required", "errors": []}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]interface{}
			if err := json.Unmarshal([]byte(tc.doc), &doc); err != nil {
				t.Fatal(err)
			}
			if got := ToGARE(doc); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %#v\nwant %#v", got, tc.want)
			}
		})
	}
	if ToGARE(nil) != nil {
		t.Error("ToGARE(nil) should be nil")
	}
}

// ptr returns a pointer to v.
func ptr[T any](v T) *T { return &v }

// TestOtherRequirements checks the parameters other than required_scopes and
// session_message that are set, as GlobusAuthorizationParameters.to_dict()
// keeps them: an empty list or false counts, null does not.
func TestOtherRequirements(t *testing.T) {
	for _, tc := range []struct {
		params string
		want   []string
	}{
		{`{"session_message": "m", "required_scopes": ["s"]}`, nil},
		{`{"session_required_identities": null, "session_required_mfa": null, "prompt": null}`, nil},
		{`{"session_required_identities": ["id1"], "session_message": "m"}`, []string{"session_required_identities"}},
		{`{"prompt": "login", "session_required_mfa": false, "session_required_single_domain": [],
		  "session_required_policies": ["p"], "required_scopes": ["s"]}`,
			[]string{"session_required_policies", "session_required_single_domain", "session_required_mfa", "prompt"}},
	} {
		var doc map[string]interface{}
		if err := json.Unmarshal([]byte(`{"code": "X", "authorization_parameters": `+tc.params+`}`), &doc); err != nil {
			t.Fatal(err)
		}
		g := ToGARE(doc)
		if g == nil {
			t.Fatalf("%s: not a GARE", tc.params)
		}
		if got := g.AuthorizationParameters.OtherRequirements(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.params, got, tc.want)
		}
	}
}
