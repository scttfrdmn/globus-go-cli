// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"fmt"
	"io"
)

// ansiYellow starts yellow text, as click.style(fg="yellow") does.
const ansiYellow = "\x1b[33m"

// ansiBrightBlue starts bright blue text, as click.style(fg="bright_blue")
// does.
const ansiBrightBlue = "\x1b[94m"

// Yellow returns s styled yellow for writing to w, as the Python CLI's
// click.echo(click.style(s, fg="yellow")) prints it: in yellow on a terminal,
// and as plain text otherwise (click drops styles for other streams).
func Yellow(w io.Writer, s string) string {
	if !isTerminal(w) {
		return s
	}
	return ansiYellow + s + ansiReset
}

// IsTerminal reports whether w is attached to a terminal: click keeps the
// colours of text it writes to w only then.
func IsTerminal(w io.Writer) bool { return isTerminal(w) }

// PrintCommandHint writes message to errOut in yellow, as the Python CLI's
// print_command_hint does. Like it, the hint is shown only in an interactive
// session (see GLOBUS_CLI_INTERACTIVE) where both out and errOut are
// terminals, so it never reaches pipes or scripts.
func PrintCommandHint(out, errOut io.Writer, message string) {
	printHint(out, errOut, message, ansiYellow)
}

// PrintCommandNote writes message to errOut in bright blue, as the Python
// CLI's print_command_hint(message, color="bright_blue") does. It is shown
// only when PrintCommandHint would be.
func PrintCommandNote(out, errOut io.Writer, message string) {
	printHint(out, errOut, message, ansiBrightBlue)
}

// printHint writes message to errOut in color in an interactive session where
// both out and errOut are terminals.
func printHint(out, errOut io.Writer, message, color string) {
	if !termIsInteractive() || !isTerminal(out) || !isTerminal(errOut) {
		return
	}
	fmt.Fprintln(errOut, color+message+ansiReset)
}
