// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors

// Package usage reports command-line usage errors as click 8.4, the
// parser of Python globus-cli 3.45.0, reports them: on stderr, the
// command's usage line, a blank line and "Error: MESSAGE", with exit status
// 2 (click.UsageError.exit_code).
//
// The Python CLI declares its own -h/--help option on every command, so
// click finds no help option of its own to name and prints no "Try ...
// for help." line.
package usage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// ExitStatus is the exit status of a usage error (click.UsageError).
const ExitStatus = 2

// SuggestCommandsAnnotation, set to "true" in a group's Annotations, makes
// NoSuchCommand suggest the group's subcommands that are close to an
// unknown name. click suggests from the commands a group has registered,
// and the Python CLI registers them lazily (by name, imported on use) in
// every group but `globus api`, so only that group suggests any.
const SuggestCommandsAnnotation = "globus-go-cli/suggest-commands"

// Line returns the usage line click prints for cmd: "Usage:", the command
// path, [OPTIONS], the argument metavars from cmd.Use (the words after the
// command name) and, for a group, "COMMAND [ARGS]...". A line too long
// for the terminal wraps as click's HelpFormatter.write_usage wraps it.
func Line(cmd *cobra.Command) string {
	pieces := append([]string{"[OPTIONS]"}, metavars(cmd)...)
	if cmd.HasSubCommands() {
		pieces = append(pieces, "COMMAND", "[ARGS]...")
	}
	return formatUsage(cmd.CommandPath(), strings.Join(pieces, " "), width(cmd))
}

// Error reports msg as click reports a UsageError: Line(cmd), a blank line
// and "Error: msg", on cmd's stderr. It silences cobra's own report and
// returns an *output.ExitStatusError with ExitStatus.
func Error(cmd *cobra.Command, msg string) error {
	fmt.Fprintf(cmd.ErrOrStderr(), "%s\n\nError: %s\n", Line(cmd), msg)
	return reported(cmd, msg)
}

// Missing reports msg, a missing argument or option, as the Python CLI's
// GlobusCommand.parse_args does: run with no arguments or options at all,
// the command prints msg (yellow on a terminal), a blank line and its help
// on stderr, with ExitStatus; otherwise msg is a usage error (see Error).
func Missing(cmd *cobra.Command, args []string, msg string) error {
	if len(args) > 0 || optionsGiven(cmd) {
		return Error(cmd, msg)
	}
	w := cmd.ErrOrStderr()
	fmt.Fprintf(w, "%s\n\n", output.Yellow(w, msg))
	writeHelp(cmd, w)
	return reported(cmd, msg)
}

// Group is the RunE of a group cmd, for when it is given no command or one
// it doesn't have, as click's Group handles them: an unknown command is
// "No such command 'NAME'." (see NoSuchCommand); options without a
// command, "Missing command."; and nothing at all prints the group's help
// on stderr (click's NoArgsIsHelpError). Each exits with ExitStatus.
func Group(cmd *cobra.Command, args []string) error {
	switch {
	case len(args) > 0:
		return NoSuchCommand(cmd, args[0])
	case optionsGiven(cmd):
		return Error(cmd, "Missing command.")
	}
	writeHelp(cmd, cmd.ErrOrStderr())
	return reported(cmd, "Missing command.")
}

// optionsGiven reports whether cmd was given any option. click sees only
// the words after a command's name, so to it `globus -F json ls` gives ls
// nothing; this counts every option on the command line.
func optionsGiven(cmd *cobra.Command) bool {
	given := false
	cmd.Flags().VisitAll(func(f *pflag.Flag) { given = given || f.Changed })
	return given
}

// NoSuchCommand reports name, which is not one of group cmd's commands, as
// click's NoSuchCommand: "No such command 'NAME'.", and close command
// names when cmd has SuggestCommandsAnnotation.
func NoSuchCommand(cmd *cobra.Command, name string) error {
	msg := fmt.Sprintf("No such command %s.", output.PyRepr(name))
	if cmd.Annotations[SuggestCommandsAnnotation] == "true" {
		var names []string
		for _, c := range cmd.Commands() {
			names = append(names, c.Name())
			names = append(names, c.Aliases...)
		}
		msg += didYouMean(closeMatches(name, names))
	}
	return Error(cmd, msg)
}

// didYouMean formats matches as click's _format_possibilities does,
// sorted, after a space; "" for no matches.
func didYouMean(matches []string) string {
	if len(matches) == 0 {
		return ""
	}
	quoted := make([]string, len(matches))
	for i, m := range sortedCopy(matches) {
		quoted[i] = output.PyRepr(m)
	}
	if len(quoted) == 1 {
		return " Did you mean " + quoted[0] + "?"
	}
	return " (Did you mean one of: " + strings.Join(quoted, ", ") + "?)"
}

// reported silences cobra's report of cmd's error, which a function in
// this package has printed, and returns it with ExitStatus.
func reported(cmd *cobra.Command, msg string) error {
	cmd.SilenceErrors = true
	return &output.ExitStatusError{Status: ExitStatus, Err: errors.New(msg)}
}

// metavars returns the words of cmd.Use after the command name.
func metavars(cmd *cobra.Command) []string {
	fields := strings.Fields(cmd.Use)
	if len(fields) < 2 {
		return nil
	}
	return fields[1:]
}

// writeHelp writes cmd's help, as its HelpFunc renders it on stdout, to w.
func writeHelp(cmd *cobra.Command, w io.Writer) {
	var buf bytes.Buffer
	own := ownOut(cmd)
	cmd.SetOut(&buf)
	cmd.HelpFunc()(cmd, nil)
	cmd.SetOut(own)
	_, _ = w.Write(buf.Bytes())
}

// ownOut returns the writer cmd.SetOut gave cmd, or nil when cmd writes to
// its parent's (or, for the root, standard output).
func ownOut(cmd *cobra.Command) io.Writer {
	out := cmd.OutOrStdout()
	inherited := io.Writer(os.Stdout)
	if cmd.HasParent() {
		inherited = cmd.Parent().OutOrStdout()
	}
	if sameWriter(out, inherited) {
		return nil
	}
	return out
}

// sameWriter reports whether a and b are the same writer, without the
// panic == gives for two values of an incomparable type.
func sameWriter(a, b io.Writer) bool {
	ta := reflect.TypeOf(a)
	return ta != nil && ta == reflect.TypeOf(b) && ta.Comparable() && a == b
}

// columns returns the terminal width click formats for, as
// shutil.get_terminal_size finds it: $COLUMNS, else standard output's
// width, else 80. It is a variable so tests can set it.
var columns = func() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS"))); err == nil && n > 0 {
		return n
	}
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}

// width returns the width of click's HelpFormatter for cmd: the terminal
// width less 2, at least 50, and at most 78 for a group. A command (the
// Python CLI's GlobusCommand) sets its max_content_width to the terminal
// width, or 80% of it from 100 columns.
func width(cmd *cobra.Command) int {
	cols := columns()
	maxWidth := 80
	if !cmd.HasSubCommands() {
		maxWidth = cols
		if cols >= 100 {
			maxWidth = int(0.8 * float64(cols))
		}
	}
	return max(min(cols, maxWidth)-2, 50)
}

// formatUsage writes the usage line of prog with args as click's
// HelpFormatter.write_usage does for the given width: args to the right
// of "Usage: PROG ", wrapped and aligned under their start; or, when that
// leaves fewer than 20 columns, on the lines after it, indented 11 columns.
func formatUsage(prog, args string, width int) string {
	const prefix = "Usage: "
	usagePrefix := prefix + prog + " "
	n := utf8.RuneCountInString(usagePrefix)
	if width >= n+20 {
		return wrapText(args, width, usagePrefix, strings.Repeat(" ", n))
	}
	indent := strings.Repeat(" ", len(prefix)+4)
	return usagePrefix + "\n" + wrapText(args, width, indent, indent)
}
