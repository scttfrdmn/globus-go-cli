// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// haTimeoutMessage is the message of haTimeoutError.
const haTimeoutMessage = "You must reauthenticate one of your identities (user@globus.org) in order to access this resource"

// haTimeoutError is the GCS Manager's 403 for a high-assurance collection
// whose authentication timeout has passed: a result document with an
// authentication_timeout detail and the authorization_parameters that
// satisfy it. Upstream has no fixture for it; this follows the GCS Manager
// API's error documents.
const haTimeoutError = `{"DATA_TYPE": "result#1.0.0", "code": "permission_denied", "http_response_code": 403,
  "has_next_page": false, "data": [],
  "detail": {"DATA_TYPE": "authentication_timeout#1.1.0", "high_assurance": true,
    "identities": ["` + testIdentityID + `"], "require_mfa": false},
  "message": "` + haTimeoutMessage + `",
  "authorization_parameters": {"session_message": "` + haTimeoutMessage + `",
    "session_required_identities": ["` + testIdentityID + `"], "session_required_mfa": false, "prompt": "login"}}`

// runCapture executes cmd with args in the given output format and returns
// stdout and stderr.
func runCapture(t *testing.T, cmd *cobra.Command, format string, args ...string) (string, string, error) {
	t.Helper()
	viper.Set("format", format)
	t.Cleanup(func() { viper.Set("format", "") })
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	cmd.SilenceUsage = true
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

// requireExitStatus fails unless err is an output.ExitStatusError with the
// auth-requirements status.
func requireExitStatus(t *testing.T, err error) {
	t.Helper()
	var statusErr *output.ExitStatusError
	if !errors.As(err, &statusErr) || statusErr.Status != 4 {
		t.Fatalf("expected exit status 4, got %#v", err)
	}
}

func TestSessionRequirementErrorSuggestsSessionUpdate(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(recorded) (int, string) { return http.StatusForbidden, haTimeoutError }

	out, errOut, err := runCapture(t, CollectionCmd(), "text", "show", testMappedID)
	requireExitStatus(t, err)
	want := "The resource you are trying to access requires you to re-authenticate.\n" +
		"message: " + haTimeoutMessage + "\n" +
		"\n" +
		"Please run:\n" +
		"\n" +
		"    globus session update " + testIdentityID + "\n" +
		"\n" +
		"to re-authenticate with the required identities.\n"
	if out != want {
		t.Errorf("stdout:\n got  %q\n want %q", out, want)
	}
	if errOut != "" {
		t.Errorf("the error should not also be printed, stderr %q", errOut)
	}
	// --map-http-status can still map the 403.
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		t.Errorf("the API error should stay reachable, got %#v", err)
	}

	// The other GCS trees handle it too, e.g. gcs endpoint role list.
	out, _, err = runCapture(t, GCSCmd(), "unix", "endpoint", "role", "list", testEndpointID)
	requireExitStatus(t, err)
	if out != want {
		t.Errorf("gcs endpoint role list stdout:\n got  %q\n want %q", out, want)
	}
	if n := strings.Count(out, "globus session update"); n != 1 {
		t.Errorf("message printed %d times", n)
	}
}

func TestSessionRequirementErrorJSONAndConsent(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(recorded) (int, string) { return http.StatusForbidden, haTimeoutError }

	// As in Python, -F json leaves the error to the JSON error handling.
	out, errOut, err := runCapture(t, CollectionCmd(), "json", "show", testMappedID)
	var statusErr *output.ExitStatusError
	if err == nil || errors.As(err, &statusErr) {
		t.Errorf("-F json should return the API error as is, got %#v", err)
	}
	if out != "" || !strings.Contains(errOut, "Error: ") {
		t.Errorf("-F json: stdout %q, stderr %q", out, errOut)
	}

	// A ConsentRequired error is Python's consent_required_hook's.
	m.gcs = func(recorded) (int, string) {
		return http.StatusForbidden, `{"code": "ConsentRequired", "message": "Missing required data_access consent",
		  "required_scopes": ["urn:globus:auth:scope:` + testEndpointID + `:manage_collections"],
		  "authorization_parameters": {"session_message": "Missing required data_access consent",
		    "required_scopes": ["urn:globus:auth:scope:` + testEndpointID + `:manage_collections"]}}`
	}
	out, _, err = runCapture(t, CollectionCmd(), "text", "show", testMappedID)
	if err == nil || errors.As(err, &statusErr) || out != "" {
		t.Errorf("ConsentRequired should not get the session message: %#v, stdout %q", err, out)
	}

	// An error without authorization_parameters is unchanged.
	m.gcs = func(recorded) (int, string) {
		return http.StatusForbidden, `{"code": "permission_denied", "http_response_code": 403, "DATA_TYPE": "result#1.0.0",
		  "detail": null, "message": "Could not list collections. Insufficient permissions", "data": [], "has_next_page": false}`
	}
	_, _, err = runCapture(t, CollectionCmd(), "text", "list", testEndpointID)
	if err == nil || errors.As(err, &statusErr) {
		t.Errorf("a plain 403 should be returned as is, got %#v", err)
	}
}

func TestWriteSessionUpdateMessage(t *testing.T) {
	const reauth = "The resource you are trying to access requires you to re-authenticate.\n"
	for _, tc := range []struct {
		name   string
		params map[string]interface{}
		want   string
	}{
		{"identities", map[string]interface{}{"session_required_identities": []interface{}{"id1", "id2"},
			"session_required_single_domain": []interface{}{"example.edu"}},
			reauth + "\nPlease run:\n\n    globus session update id1 id2\n\nto re-authenticate with the required identities.\n"},
		{"domains", map[string]interface{}{"session_required_identities": []interface{}{},
			"session_required_single_domain": []interface{}{"example.edu", "example.org"}},
			reauth + "\nPlease run:\n\n    globus session update example.edu example.org\n\nto re-authenticate with the required identities.\n"},
		{"policy list", map[string]interface{}{"session_required_policies": []interface{}{"p1", "p2"}},
			reauth + "\nPlease run:\n\n    globus session update --policy 'p1,p2'\n\nto re-authenticate with the required identities.\n"},
		{"policy string", map[string]interface{}{"session_required_policies": "p1,p2", "session_message": "Policy!"},
			reauth + "message: Policy!\n\nPlease run:\n\n    globus session update --policy 'p1,p2'\n\nto re-authenticate with the required identities.\n"},
		{"nothing required", map[string]interface{}{"session_required_mfa": true, "session_message": ""},
			reauth + "\nPlease use \"globus session update\" to re-authenticate with specific identities.\n"},
		{"wrong types", map[string]interface{}{"session_required_identities": "id1", "session_message": 7,
			"session_required_single_domain": []interface{}{"example.edu", 1}},
			reauth + "\nPlease use \"globus session update\" to re-authenticate with specific identities.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			writeSessionUpdateMessage(&b, parseSessionRequirements(tc.params))
			if b.String() != tc.want {
				t.Errorf("got  %q\nwant %q", b.String(), tc.want)
			}
		})
	}
}

// guestTimeoutServices answers a guest collection create on the mapped
// collection (high assurance or not) with the session timeout error.
func guestTimeoutServices(t *testing.T, highAssurance bool) *mockServices {
	t.Helper()
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) {
		switch r.Method + " " + r.Path {
		case "GET /api/collections/" + testMappedID:
			return http.StatusOK, gcsResult(mappedCollectionDoc(m.gcsURL, highAssurance))
		case "POST /api/collections":
			return http.StatusForbidden, haTimeoutError
		}
		t.Errorf("unexpected GCS request %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{"code":"not_found"}`
	}
	return m
}

func TestCreateGuestSessionTimeoutAsksForLogin(t *testing.T) {
	for _, tc := range []struct {
		name          string
		highAssurance bool
		loginGCSID    string
	}{
		{"high assurance", true, testEndpointID},
		// The data_access consent on the mapped collection is named too.
		{"data access", false, testEndpointID + ":" + testMappedID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guestTimeoutServices(t, tc.highAssurance)
			for _, format := range []string{"text", "json"} {
				out, errOut, err := runCapture(t, CollectionCmd(), format, "create", "guest", testMappedID, "/", "HA Guest",
					"--user-credential-id", testCredentialID, "--identity-id", testIdentityID)
				requireExitStatus(t, err)
				want := "MissingLoginError: Session timeout detected; Re-authentication required.\n" +
					"Please run:\n\n  globus login --gcs " + tc.loginGCSID + " --force\n\n"
				if errOut != want {
					t.Errorf("%s stderr:\n got  %q\n want %q", format, errOut, want)
				}
				if out != "" {
					t.Errorf("%s: unexpected stdout %q", format, out)
				}
				// Python's MissingLoginError is not an API error, so
				// --map-http-status does not apply to it.
				var apiErr *core.APIError
				if errors.As(err, &apiErr) {
					t.Errorf("%s: the API error should not be reachable", format)
				}
			}
		})
	}
}

func TestCreateMappedSessionTimeoutUsesSessionHook(t *testing.T) {
	m := newMockServices(t)
	m.gcs = func(r recorded) (int, string) {
		if r.Method == http.MethodGet && r.Path == "/api/storage_gateways" {
			return http.StatusOK, gcsResult(fixtureStorageGateway1)
		}
		return http.StatusForbidden, haTimeoutError
	}
	// Python checks for the timeout only in create guest; create mapped
	// gets the session_hook's message.
	out, errOut, err := runCapture(t, CollectionCmd(), "text", "create", "mapped", testEndpointID, "Mapped",
		"--identity-id", testIdentityID)
	requireExitStatus(t, err)
	if !strings.Contains(out, "globus session update "+testIdentityID) || strings.Contains(errOut, "MissingLoginError") {
		t.Errorf("stdout %q, stderr %q", out, errOut)
	}
}
