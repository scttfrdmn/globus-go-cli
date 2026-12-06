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
