// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"fmt"
	"io"
	"strings"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// The Python CLI's default re-authentication messages
// (exception_handling/messages.py).
const (
	// DefaultSessionReauthMessage is DEFAULT_SESSION_REAUTH_MESSAGE.
	DefaultSessionReauthMessage = "The resource you are trying to access requires you to re-authenticate."
	// DefaultConsentReauthMessage is DEFAULT_CONSENT_REAUTH_MESSAGE.
	DefaultConsentReauthMessage = "The resource you are trying to access requires you to " +
		"consent to additional access for the Globus CLI."
)

// unauthorizedUserMessage is _UNAUTHORIZED_USER_MESSAGE. The Python CLI's
// variant for GLOBUS_CLI_CLIENT_ID/GLOBUS_CLI_CLIENT_SECRET logins does not
// apply: the Go CLI has user logins only.
const unauthorizedUserMessage = "No Authentication provided.\n" +
	"Please run:\n\n" +
	"    globus login\n\n" +
	"to ensure that you are logged in."

// writeUnauthorized is emit_unauthorized_message, on stderr.
func writeUnauthorized(errOut io.Writer) {
	fmt.Fprintln(errOut, yellow(errOut, "MissingLoginError: ")+unauthorizedUserMessage)
}

// writeSessionUpdate is emit_session_update_message: message, then the
// "globus session update" command for the required identities (or
// domains), or for the required policies, or a general suggestion to run
// it, each with a --scope option per scope.
func writeSessionUpdate(w io.Writer, message string, identities, domains, policies, scopes []string) {
	fmt.Fprintln(w, message)
	var scopeArgs strings.Builder
	for _, s := range scopes {
		fmt.Fprintf(&scopeArgs, " --scope '%s'", s)
	}
	switch {
	case len(identities) > 0 || len(domains) > 0:
		targets := identities
		if len(targets) == 0 {
			targets = domains
		}
		fmt.Fprintf(w, "\nPlease run:\n\n    globus session update %s%s\n\nto re-authenticate with the required identities.\n",
			strings.Join(targets, " "), scopeArgs.String())
	case len(policies) > 0:
		fmt.Fprintf(w, "\nPlease run:\n\n    globus session update --policy '%s'%s\n\nto re-authenticate with the required identities.\n",
			strings.Join(policies, ","), scopeArgs.String())
	default:
		fmt.Fprintf(w, "\nPlease use \"globus session update%s\" to re-authenticate with specific identities.\n", scopeArgs.String())
	}
}

// writeConsentRequired is emit_consent_required_message: message, then the
// "globus session consent" command for the scopes.
func writeConsentRequired(w io.Writer, message string, scopes []string) {
	fmt.Fprintln(w, message)
	quoted := make([]string, len(scopes))
	for i, s := range scopes {
		quoted[i] = "'" + s + "'"
	}
	fmt.Fprintf(w, "\nPlease run:\n\n  globus session consent %s\n\nto login with the required scopes.\n", strings.Join(quoted, " "))
}

// writeGARE is emit_message_for_gare: the session update command when g
// requires session policies, identities or a domain (with its scopes), else
// the consent command when it requires scopes, else nothing. message
// replaces the default message, if not empty.
func writeGARE(w io.Writer, g *GARE, message string) {
	p := g.AuthorizationParameters
	switch {
	case len(p.SessionRequiredPolicies) > 0 || len(p.SessionRequiredIdentities) > 0 || len(p.SessionRequiredSingleDomain) > 0:
		if message == "" {
			message = DefaultSessionReauthMessage
		}
		writeSessionUpdate(w, message, p.SessionRequiredIdentities, p.SessionRequiredSingleDomain, p.SessionRequiredPolicies, p.RequiredScopes)
	case len(p.RequiredScopes) > 0:
		if message == "" {
			message = DefaultConsentReauthMessage
		}
		writeConsentRequired(w, message, p.RequiredScopes)
	}
}

// errorTextPrefix is PrintableErrorField.TEXT_PREFIX.
const errorTextPrefix = "Globus CLI Error:"

// field is the Python CLI's PrintableErrorField: a name and the str() of
// its value.
type field struct {
	name, value string
	multiline   bool
}

// text formats the field for text output: the name padded to the width of
// errorTextPrefix and the value, or for a multiline value the name and
// then each line indented past the prefix.
func (f field) text() string {
	name := f.name + ":"
	if !f.multiline || !strings.Contains(f.value, "\n") {
		return fmt.Sprintf("%-*s %s", len(errorTextPrefix), name, f.value)
	}
	spacer := "\n" + strings.Repeat(" ", len(errorTextPrefix)+1)
	return name + spacer + strings.Join(strings.Split(f.value, "\n"), spacer)
}

// writeErrorInfo is write_error_info, on stderr: for -F json, an object of
// error_name and the fields (sorted, indented) in yellow; otherwise "Globus
// CLI Error: A(n) NAME Occurred." with NAME bold red, and the fields in
// yellow.
func (h *hookContext) writeErrorInfo(name string, fields []field) {
	w := h.errOut
	if h.json {
		doc := map[string]string{"error_name": name}
		for _, f := range fields {
			doc[f.name] = f.value
		}
		data, err := output.MarshalPython(doc, true)
		if err != nil {
			data = []byte(fmt.Sprint(doc))
		}
		fmt.Fprintln(w, yellow(w, string(data)))
		return
	}
	article := "A"
	if strings.ContainsAny(name[:1], "aeiouAEIOU") {
		article = "An"
	}
	lines := make([]string, len(fields))
	for i, f := range fields {
		lines[i] = f.text()
	}
	fmt.Fprintf(w, "%s %s %s Occurred.\n%s\n", errorTextPrefix, article, redBold(w, name), yellow(w, strings.Join(lines, "\n")))
}
