// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// defaultSessionReauthMessage is the Python CLI's
// DEFAULT_SESSION_REAUTH_MESSAGE.
const defaultSessionReauthMessage = "The resource you are trying to access requires you to re-authenticate."

// sessionTimeoutMessage is the message of the MissingLoginError the Python
// CLI's "collection create guest" raises for a high-assurance session
// timeout.
const sessionTimeoutMessage = "Session timeout detected; Re-authentication required."

// withAuthErrorHooks makes every command under c report unmet authentication
// requirements as the Python CLI's exception hooks do (see
// handleAuthErrors), and returns c. Applying it to a tree twice is harmless.
func withAuthErrorHooks(c *cobra.Command) *cobra.Command {
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			return handleAuthErrors(cmd, run(cmd, args))
		}
	}
	for _, child := range c.Commands() {
		withAuthErrorHooks(child)
	}
	return c
}

// handleAuthErrors reports a command's error as the Python CLI's
// missing_login_error_hook and session_hook do, when it is one they handle,
// and returns an output.ExitStatusError with the exit status they use (4).
// Cobra's own "Error: ..." line is suppressed for these. Other errors are
// returned as they are.
//
//   - A missingLoginError prints "MissingLoginError: " and its message to
//     stderr.
//   - An API error whose document has authorization_parameters (a session
//     requirement, e.g. a high-assurance collection's authentication timeout)
//     prints, on stdout, that you must re-authenticate and the "globus session
//     update" command that does so. As in Python, -F json output and
//     ConsentRequired errors are left to the other error handling, and
//     --map-http-status still maps the error's HTTP status.
func handleAuthErrors(cmd *cobra.Command, err error) error {
	if err == nil {
		return nil
	}
	var handled *output.ExitStatusError
	if errors.As(err, &handled) {
		return err
	}

	var login *missingLoginError
	if errors.As(err, &login) {
		errOut := cmd.ErrOrStderr()
		fmt.Fprintln(errOut, output.Yellow(errOut, "MissingLoginError: ")+login.message)
		cmd.SilenceErrors = true
		return &output.ExitStatusError{Status: output.AuthRequirementsExitStatus, Err: err}
	}

	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.Details == nil {
		return err
	}
	// Python's json_error_handler and consent_required_hook come first.
	if formatter(cmd).Format == output.FormatJSON || consentRequired(apiErr.Details) {
		return err
	}
	params, ok := apiErr.Details["authorization_parameters"].(map[string]interface{})
	if !ok {
		return err
	}
	writeSessionUpdateMessage(cmd.OutOrStdout(), parseSessionRequirements(params))
	cmd.SilenceErrors = true
	return &output.ExitStatusError{Status: output.AuthRequirementsExitStatus, Err: err}
}

// sessionRequirements are the fields of an error's authorization_parameters
// that the Python CLI's session_hook reads (globus-sdk-python's
// AuthorizationParameterInfo). A field of the wrong type is nil.
type sessionRequirements struct {
	message    string
	identities []string
	domains    []string
	policies   []string
}

// parseSessionRequirements reads authorization_parameters as
// AuthorizationParameterInfo does: session_message must be a string, the
// identity and domain lists lists of strings, and session_required_policies
// a list of strings or a comma-separated string.
func parseSessionRequirements(params map[string]interface{}) sessionRequirements {
	r := sessionRequirements{
		identities: stringList(params["session_required_identities"]),
		domains:    stringList(params["session_required_single_domain"]),
		policies:   stringList(params["session_required_policies"]),
	}
	r.message, _ = params["session_message"].(string)
	if s, ok := params["session_required_policies"].(string); ok {
		r.policies = strings.Split(s, ",")
	}
	return r
}

// writeSessionUpdateMessage prints the Python CLI's
// emit_session_update_message for r: the session message, then the "globus
// session update" command for the required identities (or domains), or for
// the required policies, or a general suggestion to run it.
func writeSessionUpdateMessage(w io.Writer, r sessionRequirements) {
	message := defaultSessionReauthMessage
	if r.message != "" {
		message += "\nmessage: " + r.message
	}
	fmt.Fprintln(w, message)

	switch {
	case len(r.identities) > 0 || len(r.domains) > 0:
		targets := r.identities
		if len(targets) == 0 {
			targets = r.domains
		}
		fmt.Fprintf(w, "\nPlease run:\n\n    globus session update %s\n\nto re-authenticate with the required identities.\n",
			strings.Join(targets, " "))
	case len(r.policies) > 0:
		fmt.Fprintf(w, "\nPlease run:\n\n    globus session update --policy '%s'\n\nto re-authenticate with the required identities.\n",
			strings.Join(r.policies, ","))
	default:
		fmt.Fprintln(w, "\nPlease use \"globus session update\" to re-authenticate with specific identities.")
	}
}

// consentRequired reports whether an error document is one the Python CLI's
// consent_required_hook handles (globus-sdk-python's ConsentRequiredInfo):
// code ConsentRequired with required_scopes (or a required_scope).
func consentRequired(doc map[string]interface{}) bool {
	if doc["code"] != "ConsentRequired" {
		return false
	}
	if scopes, ok := doc["required_scopes"].([]interface{}); ok && stringList(scopes) != nil {
		return len(scopes) > 0
	}
	_, ok := doc["required_scope"].(string)
	return ok
}

// stringList returns v as a []string when it is a JSON array of strings, and
// nil otherwise.
func stringList(v interface{}) []string {
	items, ok := v.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil
		}
		out = append(out, s)
	}
	return out
}

// missingLoginError is the Python CLI's MissingLoginError: a login the
// command needs is missing or must be redone. Its message names the problem
// and the login command that resolves it.
type missingLoginError struct {
	message string
}

// newMissingLoginError returns a missingLoginError with the Python CLI's
// message layout.
func newMissingLoginError(errorMessage, loginCommand string) *missingLoginError {
	return &missingLoginError{message: fmt.Sprintf("%s\nPlease run:\n\n  %s\n", errorMessage, loginCommand)}
}

// Error returns the error's message.
func (e *missingLoginError) Error() string { return e.message }

// isSessionTimeoutError reports whether err is the GCS Manager's refusal for
// a high-assurance session that has timed out, as the Python CLI's
// _is_session_timeout_error (collection create guest) detects it: HTTP 403
// with a detail document whose DATA_TYPE starts with "authentication_timeout".
func isSessionTimeoutError(err error) bool {
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		return false
	}
	detail, ok := apiErr.Details["detail"].(map[string]interface{})
	if !ok {
		return false
	}
	dataType, ok := detail["DATA_TYPE"].(string)
	return ok && strings.HasPrefix(dataType, "authentication_timeout")
}
