// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"strings"
	"testing"
)

// TestFillText compares fillText with Python 3's textwrap.fill(s, width=80).
func TestFillText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"This flow definition is invalid because the state machine-like structure references a non-existent state named StepTwo; well-known problems include mis-typed names and co-dependent states.",
			"This flow definition is invalid because the state machine-like structure\nreferences a non-existent state named StepTwo; well-known problems include mis-\ntyped names and co-dependent states."},
		{strings.Repeat("A", 130), strings.Repeat("A", 80) + "\n" + strings.Repeat("A", 50)},
		{"x " + strings.Repeat("pre-", 40) + " end\tof\ttext",
			"x pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-\npre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-pre-\npre- end  of      text"},
		{strings.Repeat("Errors -- and em--dashes--here should wrap; ", 4),
			"Errors -- and em--dashes--here should wrap; Errors -- and em--dashes--here\nshould wrap; Errors -- and em--dashes--here should wrap; Errors -- and em--\ndashes--here should wrap;"},
	} {
		if got := fillText(tc.in, 80); got != tc.want {
			t.Errorf("fillText(%q):\n got  %q\n want %q", tc.in, got, tc.want)
		}
	}
}

func TestJSONPathFromLoc(t *testing.T) {
	for _, tc := range []struct {
		loc  interface{}
		want string
	}{
		{[]interface{}{"definition", "States", "Step1"}, "$.definition.States.Step1"},
		{[]interface{}{"a", float64(0), "b.c", `x\y`, true}, `$.a[0]['b.c']['x\\y'][True]`},
		{"ab", "$.a.b"},
	} {
		if got := jsonPathFromLoc(tc.loc); got != tc.want {
			t.Errorf("jsonPathFromLoc(%#v) = %s, want %s", tc.loc, got, tc.want)
		}
	}
}
