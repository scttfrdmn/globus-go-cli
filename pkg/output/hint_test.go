// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"io"
	"testing"
)

func TestYellow(t *testing.T) {
	var term, plain bytes.Buffer
	origIsTerminal := isTerminal
	t.Cleanup(func() { isTerminal = origIsTerminal })
	isTerminal = func(w io.Writer) bool { return w == &term }
	if got := Yellow(&term, "MissingLoginError: "); got != "\x1b[33mMissingLoginError: \x1b[0m" {
		t.Errorf("terminal: %q", got)
	}
	if got := Yellow(&plain, "MissingLoginError: "); got != "MissingLoginError: " {
		t.Errorf("not a terminal: %q", got)
	}
}

func TestPrintCommandHint(t *testing.T) {
	var out, errOut bytes.Buffer
	cases := []struct {
		name                     string
		interactive              string
		outTerminal, errTerminal bool
		want                     string
	}{
		{"interactive terminals", "1", true, true, "\x1b[33mhint\n\x1b[0m\n"},
		{"not interactive", "0", true, true, ""},
		{"stdout redirected", "1", false, true, ""},
		{"stderr redirected", "1", true, false, ""},
	}
	origIsTerminal := isTerminal
	t.Cleanup(func() { isTerminal = origIsTerminal })
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(interactiveEnvVar, tc.interactive)
			isTerminal = func(w io.Writer) bool {
				return (w == &out && tc.outTerminal) || (w == &errOut && tc.errTerminal)
			}
			out.Reset()
			errOut.Reset()
			PrintCommandHint(&out, &errOut, "hint\n")
			if got := errOut.String(); got != tc.want {
				t.Errorf("stderr %q, want %q", got, tc.want)
			}
			if out.Len() != 0 {
				t.Errorf("unexpected stdout %q", out.String())
			}
		})
	}
}

// TestPrintCommandNote checks the bright blue hint of
// print_command_hint(message, color="bright_blue"), shown only when
// PrintCommandHint would be.
func TestPrintCommandNote(t *testing.T) {
	var out, errOut bytes.Buffer
	origIsTerminal := isTerminal
	t.Cleanup(func() { isTerminal = origIsTerminal })
	isTerminal = func(w io.Writer) bool { return w == &out || w == &errOut }

	t.Setenv(interactiveEnvVar, "1")
	PrintCommandNote(&out, &errOut, "\nNOTE: x")
	if got, want := errOut.String(), "\x1b[94m\nNOTE: x\x1b[0m\n"; got != want {
		t.Errorf("stderr %q, want %q", got, want)
	}

	errOut.Reset()
	t.Setenv(interactiveEnvVar, "0")
	PrintCommandNote(&out, &errOut, "\nNOTE: x")
	if errOut.Len() != 0 || out.Len() != 0 {
		t.Errorf("not interactive: stdout %q, stderr %q", out.String(), errOut.String())
	}
}
