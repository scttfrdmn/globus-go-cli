// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package usage

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// Validate returns a cobra Args validator that checks a command's
// arguments with validate, and then its options (see checkFlags), and
// reports what they reject as click does:
//
//   - too few arguments: "Missing argument 'ENDPOINT_ID'." (see Missing),
//     naming the first missing metavar of the command's Use;
//   - too many: "Got unexpected extra argument (x)", or "arguments (x y)";
//   - anything else validate rejects: its message, as a usage error.
//
// A nil validate accepts the arguments cmd.Use names: none for a Use of
// just the command name, any number after a metavar ending in "...", and
// at least those not in brackets.
func Validate(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		check := validate
		if check == nil {
			check = useArgs
		}
		if err := check(cmd, args); err != nil {
			var done *output.ExitStatusError
			if errors.As(err, &done) {
				return err
			}
			return argsError(cmd, args, check, err)
		}
		return checkFlags(cmd, args)
	}
}

// argSpec is what cmd.Use says of a command's arguments.
type argSpec struct {
	metavars []string
	required int  // metavars not in brackets
	variadic bool // a metavar ends in "..."
}

// specOf returns the argSpec of cmd.Use.
func specOf(cmd *cobra.Command) argSpec {
	s := argSpec{metavars: metavars(cmd)}
	for _, m := range s.metavars {
		if !strings.HasPrefix(m, "[") {
			s.required++
		}
		if strings.HasSuffix(m, "...") || strings.HasSuffix(m, "...]") {
			s.variadic = true
		}
	}
	return s
}

// useArgs accepts the arguments cmd.Use names (see Validate).
func useArgs(cmd *cobra.Command, args []string) error {
	s := specOf(cmd)
	if len(args) < s.required || (!s.variadic && len(args) > len(s.metavars)) {
		return fmt.Errorf("%s takes %d to %d arguments, not %d", cmd.CommandPath(), s.required, len(s.metavars), len(args))
	}
	return nil
}

// argsError reports args, which check rejected with err, as click reports
// them. Whether arguments are missing or extra is what check accepts: a
// longer list (padded with placeholders) means missing ones, a shorter
// prefix of args extra ones. A check that looks at the values too (an
// argument that must be an HTTP method, say) may accept neither, and then
// cmd.Use decides: fewer arguments than it names are missing ones, more
// extra ones. Otherwise err is the message.
func argsError(cmd *cobra.Command, args []string, check cobra.PositionalArgs, err error) error {
	s := specOf(cmd)
	missing := func() error {
		return Missing(cmd, args, fmt.Sprintf("Missing argument '%s'.", s.metavars[len(args)]))
	}
	if len(args) < s.required {
		return missing()
	}
	padded := append([]string(nil), args...)
	for len(padded) < len(s.metavars) {
		padded = append(padded, "x")
		if check(cmd, padded) == nil {
			return missing()
		}
	}
	for k := len(args) - 1; k >= 0; k-- {
		if check(cmd, args[:k]) == nil {
			return extraArgs(cmd, args[k:])
		}
	}
	if !s.variadic && len(args) > len(s.metavars) {
		return extraArgs(cmd, args[len(s.metavars):])
	}
	if len(args) < len(s.metavars) {
		return missing()
	}
	return Error(cmd, err.Error())
}

// extraArgs reports extra, arguments cmd takes no metavar for, as click's
// Command.parse_args does.
func extraArgs(cmd *cobra.Command, extra []string) error {
	noun := "argument"
	if len(extra) > 1 {
		noun = "arguments"
	}
	return Error(cmd, fmt.Sprintf("Got unexpected extra %s (%s)", noun, strings.Join(extra, " ")))
}
