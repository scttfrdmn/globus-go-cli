// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package collection

import (
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
)

// wrongEntityTypeError is the Python CLI's WrongEntityTypeError as this
// package raises it: the error the hooks print, and the kind of entity
// found, from which the command to suggest is picked once the command's
// path is known (see suggestCommands).
type wrongEntityTypeError struct {
	*errhooks.WrongEntityTypeError
	actual entityKind
}

// Unwrap returns the error the hooks print.
func (e *wrongEntityTypeError) Unwrap() error { return e.WrongEntityTypeError }

// wrongTypeError returns the Python CLI's WrongEntityTypeError for id,
// which was expected to be expected (e.g. "a collection ID") but is an
// entity of kind actual. As in Python, the ID is named in canonical form.
func wrongTypeError(id, expected string, actual entityKind) error {
	id = canonicalUUID(id)
	return &wrongEntityTypeError{
		WrongEntityTypeError: &errhooks.WrongEntityTypeError{
			EndpointID:      id,
			ExpectedMessage: fmt.Sprintf("Expected %s to be %s.", id, expected),
			ActualMessage:   fmt.Sprintf("Instead, found it was of type '%s'.", actual.niceName()),
		},
		actual: actual,
	}
}

// Kinds the Python CLI's EntityType groups.
var (
	// traditionalEndpoints is EntityType.traditional_endpoints().
	traditionalEndpoints = []entityKind{kindGCPMapped, kindGCPGuest, kindGCSv4Host, kindGCSv4Share}
	// nonGCSv5Collections is EntityType.non_gcsv5_collection_types().
	nonGCSv5Collections = []entityKind{kindGCPMapped, kindGCPGuest, kindGCSv5Endpoint, kindGCSv4Host, kindGCSv4Share, kindUnrecognized}
)

// shouldUse is one of the Python CLI's SHOULD_USE_MAPPINGS: for one of
// commands given an entity of one of kinds, the command to run instead.
type shouldUse struct {
	kinds    []entityKind
	commands []string
	use      string
}

// shouldUseMappings are the SHOULD_USE_MAPPINGS for this package's
// commands (the others are for `endpoint` commands), in precedence order.
var shouldUseMappings = []shouldUse{
	{[]entityKind{kindGCPMapped}, []string{"globus collection update", "globus gcs collection update"}, "globus gcp update mapped"},
	{[]entityKind{kindGCPGuest}, []string{"globus collection update", "globus gcs collection update"}, "globus gcp update guest"},
	{traditionalEndpoints, []string{"globus collection update", "globus gcs collection update"}, "globus endpoint update"},
	{traditionalEndpoints, []string{"globus collection delete", "globus gcs collection delete"}, "globus endpoint delete"},
	{nonGCSv5Collections, []string{"globus collection show", "globus gcs collection show"}, "globus endpoint show"},
}

// shouldUseCommand is WrongEntityTypeError.should_use_command: the command
// to run instead of commandPath for an entity of kind actual, or "" if
// there is none.
func shouldUseCommand(commandPath string, actual entityKind) string {
	for _, m := range shouldUseMappings {
		if slices.Contains(m.commands, commandPath) && slices.Contains(m.kinds, actual) {
			return m.use
		}
	}
	return ""
}

// suggestCommands makes each command in the tree under c fill in, on a
// wrongEntityTypeError it returns, the command to run instead, from the
// command's path, as Python's error does from the click context's
// command_path.
func suggestCommands(c *cobra.Command) {
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			err := run(cmd, args)
			var wrong *wrongEntityTypeError
			if errors.As(err, &wrong) {
				wrong.ShouldUse = shouldUseCommand(cmd.CommandPath(), wrong.actual)
			}
			return err
		}
	}
	for _, child := range c.Commands() {
		suggestCommands(child)
	}
}
