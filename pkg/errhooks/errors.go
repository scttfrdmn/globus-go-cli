// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import "fmt"

// MissingLoginError is the Python CLI's MissingLoginError: a login the
// command needs is missing or must be redone. The hooks print it on stderr
// after a yellow "MissingLoginError: " and exit with status 4.
type MissingLoginError struct {
	// Message names the problem and the login command that resolves it.
	Message string
}

// NewMissingLoginError returns a MissingLoginError with the Python CLI's
// message layout: errorMessage, then "Please run:" and loginCommand.
func NewMissingLoginError(errorMessage, loginCommand string) *MissingLoginError {
	return &MissingLoginError{Message: fmt.Sprintf("%s\nPlease run:\n\n  %s\n", errorMessage, loginCommand)}
}

// Error returns the error's message.
func (e *MissingLoginError) Error() string { return e.Message }

// AuthRequirementsError is the Python CLI's CLIAuthRequirementsError:
// authentication requirements the CLI itself found unmet, such as a timer
// that is missing a consent. The hooks print the "globus session" command
// that meets GARE's requirements, then Epilog, and exit with status 4 (255
// if GARE is nil).
//
// Origin is the API error the requirements came from, if any. As in Python,
// a hook earlier in the chain that matches Origin (null data, -F json)
// handles Origin instead. AuthRequirementsError does not wrap Origin, so
// --map-http-status applies only then.
type AuthRequirementsError struct {
	// Message replaces the default re-authentication message, if not empty.
	Message string
	// GARE holds the requirements.
	GARE *GARE
	// Epilog is printed after the suggested command, if not empty.
	Epilog string
	// Origin is the error the requirements came from, if any.
	Origin error
}

// Error returns the error's message.
func (e *AuthRequirementsError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "unmet authentication requirements"
}

// WrongEntityTypeError is the Python CLI's WrongEntityTypeError: an
// endpoint or collection ID names the wrong kind of entity for the command.
// The hooks print the two messages in yellow, then the command to use
// instead (or that the operation is not supported), on stderr, and exit
// with status 3.
type WrongEntityTypeError struct {
	// EndpointID is the ID the command was given.
	EndpointID string
	// ExpectedMessage says what kind of entity was expected, e.g.
	// "Expected ID to be a collection ID.".
	ExpectedMessage string
	// ActualMessage says what it is, e.g. "Instead, found it was of type
	// 'Globus Connect Server v5 Endpoint'.".
	ActualMessage string
	// ShouldUse is the command to run instead (without the ID), or empty if
	// the operation does not apply to this kind of entity.
	ShouldUse string
}

// Error returns the expected and actual messages.
func (e *WrongEntityTypeError) Error() string { return e.ExpectedMessage + " " + e.ActualMessage }
