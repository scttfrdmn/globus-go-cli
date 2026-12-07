// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package errhooks reports a command's error as Python globus-cli 3.45.0's
// exception hooks (globus_cli/exception_handling) do: an ordered chain of
// hooks, each with a match condition, that prints the error and picks the
// process exit status. The first hook that matches handles the error.
//
// API errors (the SDK's core.APIError) are read as globus-sdk-python reads a
// GlobusAPIError: its class (TransferAPIError, AuthAPIError, ...) follows the
// service the request went to, and its code, messages and request_id are
// parsed from the response document the same way. The chain, in order:
//
//   - null data: the response has no JSON document (exit 1)
//   - JSON output (-F json): the response document, on stderr (exit 1)
//   - internal auth requirements (AuthRequirementsError) (exit 4)
//   - a Flows error that is a Globus Auth Requirements Error (exit 4)
//   - ConsentRequired with required_scopes (exit 4)
//   - authorization_parameters: a session requirement (exit 4)
//   - MissingLoginError (exit 4)
//   - WrongEntityTypeError (exit 3)
//   - Auth: UNAUTHORIZED, invalid_grant, then any Auth error (exit 1)
//   - Transfer: ClientError.AuthenticationFailed, then any (exit 1)
//   - Flows: UNPROCESSABLE_ENTITY, then any (exit 1)
//   - Search: BadRequest.ValidationError, then any (exit 1)
//   - any other API error (exit 1)
//   - a network error (exit 1)
//
// A --map-http-status entry for an API error's status still wins over the
// hook's exit status (see output.ExitStatusError). Errors no hook handles
// are returned unchanged.
package errhooks

import (
	"errors"
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// Install makes every command in the tree under root report its errors
// through Handle, and returns root. The CLI's root command does this for
// every command; Install is for a command tree run on its own, as in tests.
// Installing twice is harmless: Handle passes on errors it already reported.
func Install(root *cobra.Command) *cobra.Command {
	if run := root.RunE; run != nil {
		root.RunE = func(cmd *cobra.Command, args []string) error {
			return Handle(cmd, run(cmd, args))
		}
	}
	for _, child := range root.Commands() {
		Install(child)
	}
	return root
}

// Handle reports err, the error cmd's RunE returned, through the first hook
// in the chain that matches it (see the package documentation), writing to
// cmd's standard output and error. It then silences cobra's own "Error:"
// line and returns an *output.ExitStatusError with the hook's exit status,
// wrapping err (or, for a hook that matched an AuthRequirementsError's
// origin, the origin) so --map-http-status can still map an API error's
// status. An error no hook handles, or one already reported (an
// *output.ExitStatusError), is returned unchanged. Handle(cmd, nil) is nil.
func Handle(cmd *cobra.Command, err error) error {
	if err == nil {
		return nil
	}
	var reported *output.ExitStatusError
	if errors.As(err, &reported) {
		return err
	}
	h := &hookContext{out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr(), json: outputIsJSON()}
	hk, s, ok := h.find(err)
	if !ok {
		return err
	}
	status := hk.run(h, s)
	cmd.SilenceErrors = true
	return &output.ExitStatusError{Status: status, Err: s.err}
}

// outputIsJSON reports whether the command's output format is JSON, as the
// Python CLI's outformat_is_json does: -F json, or a --jmespath expression.
func outputIsJSON() bool {
	return output.NewFormatter(viper.GetString("format"), io.Discard).Format == output.FormatJSON
}

// hookContext is what a hook writes to and reads the output format from.
type hookContext struct {
	out, errOut io.Writer
	json        bool
}

// hook is one of the Python CLI's exception hooks: match is its condition,
// and run prints the error and returns the exit status.
type hook struct {
	name  string
	match func(h *hookContext, s *subject) bool
	run   func(h *hookContext, s *subject) int
}

// find returns the first hook in the chain that matches err, as the Python
// CLI's invoke_exception_handler finds it, and the subject it handles. As in
// Python, a hook that does not match an AuthRequirementsError may match its
// origin instead, and then handles the origin. ok is false if no hook
// matches.
func (h *hookContext) find(err error) (hk hook, s *subject, ok bool) {
	s = newSubject(err)
	var origin *subject
	if s.authReq != nil && s.authReq.Origin != nil {
		origin = newSubject(s.authReq.Origin)
	}
	for _, hk := range chain {
		if hk.match(h, s) {
			return hk, s, true
		}
		if origin != nil && hk.match(h, origin) {
			return hk, origin, true
		}
	}
	return hook{}, nil, false
}

// subject is an error as the hooks see it: the Python exception it stands
// for. At most one of the typed fields is set, for the outermost error in
// err's chain that the hooks know.
type subject struct {
	err       error
	api       *apiError
	authReq   *AuthRequirementsError
	login     *MissingLoginError
	wrongType *WrongEntityTypeError
	network   *networkError
}

// newSubject finds the outermost error in err's chain that stands for one
// of the Python exceptions the hooks handle. A network error that wraps an
// API error stands for the API error: core.Client reports an authorizer's
// failure, such as a token refresh the token endpoint refused, as a
// NetworkError wrapping the token endpoint's error, which Python raises
// as is. Likewise, a network error that wraps a MissingLoginError (an
// authorizer that found the login unusable, such as a refresh as a
// templated client Globus Auth rejected) stands for the MissingLoginError.
// An API error that did not come from a response and a network error that
// is not a failed request stop the search: the hooks leave those to the
// default error message.
func newSubject(err error) *subject {
	s := &subject{err: err}
	walk(err, func(e error) bool {
		switch e := e.(type) {
		case *AuthRequirementsError:
			s.authReq = e
		case *MissingLoginError:
			s.login = e
		case *WrongEntityTypeError:
			s.wrongType = e
		case *core.APIError:
			s.api = newAPIError(e)
		case *core.NetworkError:
			var login *MissingLoginError
			var apiErr *core.APIError
			switch {
			case errors.As(e.Err, &login):
				s.login = login
			case errors.As(e.Err, &apiErr):
				s.api = newAPIError(apiErr)
			default:
				s.network = newNetworkError(e)
			}
		default:
			return false
		}
		return true
	})
	return s
}

// walk calls visit on err and the errors it wraps, depth first, until visit
// returns true. It reports whether visit did.
func walk(err error, visit func(error) bool) bool {
	for err != nil {
		if visit(err) {
			return true
		}
		switch u := err.(type) {
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				if walk(e, visit) {
					return true
				}
			}
			return false
		case interface{ Unwrap() error }:
			err = u.Unwrap()
		default:
			return false
		}
	}
	return false
}

// ANSI styles, as click.style writes them.
const (
	ansiRed    = "\x1b[31m"
	ansiYellow = "\x1b[33m"
	ansiBold   = "\x1b[1m"
	ansiReset  = "\x1b[0m"
)

// isTerminal reports whether w is a terminal. It is a variable so tests can
// simulate one.
var isTerminal = output.IsTerminal

// style returns s with the ANSI styles for writing to w, as click.echo
// prints click.style(s, ...): styled on a terminal, plain otherwise.
func style(w io.Writer, s string, styles ...string) string {
	if len(styles) == 0 || !isTerminal(w) {
		return s
	}
	out := ""
	for _, st := range styles {
		out += st
	}
	return out + s + ansiReset
}

// yellow is click.style(s, fg="yellow") for w.
func yellow(w io.Writer, s string) string { return style(w, s, ansiYellow) }

// redBold is click.style(s, fg="red", bold=True) for w.
func redBold(w io.Writer, s string) string { return style(w, s, ansiRed, ansiBold) }
