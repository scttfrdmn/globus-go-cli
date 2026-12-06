// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

// TestWrapRecordValueMatchesPython checks wrapRecordValue against the Python
// CLI's RecordPrinter._wrap_value (textwrap.TextWrapper), whose output for
// each case was captured from CPython.
func TestWrapRecordValueMatchesPython(t *testing.T) {
	pad := func(n int) string { return strings.Repeat(" ", n) }
	cases := []struct {
		name          string
		value         string
		indent, width int
		want          string
	}{
		{"prose", "The finest in machines that go 'ping!' and 'whomp!' and 'bzzt!', built by the University of Chicago Golem Lab for research computing.", 23, 80,
			"The finest in machines that go 'ping!' and 'whomp!' and\n" + pad(23) + "'bzzt!', built by the University of Chicago Golem Lab for\n" + pad(23) + "research computing."},
		{"hyphens", "A well-known, state-of-the-art multi-institution collaboration on long-term data-intensive x-ray science and e-mail re-use.", 23, 60,
			"A well-known, state-of-the-art multi-\n" + pad(23) + "institution collaboration on long-\n" + pad(23) + "term data-intensive x-ray science and\n" + pad(23) + "e-mail re-use."},
		{"em-dash", "This group is for staff--and only staff--of the lab; others--please ask first. Really--truly.", 23, 50,
			"This group is for staff--\n" + pad(23) + "and only staff--of the lab;\n" + pad(23) + "others--please ask first.\n" + pad(23) + "Really--truly."},
		{"truncate", "Line one of the terms.\n\nLine two of the terms.\nLine three\nLine four\nLine five\nLine six\nLine seven", 23, 80,
			"Line one of the terms.\n" + pad(23) + "Line two of the terms.\n" + pad(23) + "Line three\n" + pad(23) + "Line four\n" + pad(23) + "Line five\n" + pad(23) + "..."},
		{"long word", "See https://example.org/a/very/long/path/that/does/not/fit/on/one/line/at/all/really/not/at/all for details.", 23, 60,
			"See https://example.org/a/very/long/p\n" + pad(23) + "ath/that/does/not/fit/on/one/line/at/\n" + pad(23) + "all/really/not/at/all for details."},
		{"tabs", "col1\tcol2\tcol3 and\tthen some more words to make it wrap around the line", 10, 40,
			"col1    col2    col3 and\n" + pad(10) + "then some more words to make\n" + pad(10) + "it wrap around the line"},
		{"leading space", "   indented start of text that is long enough to wrap onto another line", 23, 50,
			"   indented start of text\n" + pad(23) + "that is long enough to wrap\n" + pad(23) + "onto another line"},
		{"narrower than indent", "abc-defgh ijk", 23, 20,
			"a\n" + pad(23) + "b\n" + pad(23) + "c\n" + pad(23) + "-\n" + pad(23) + "d\n" + pad(23) + ".\n" + pad(23) + ".\n" + pad(23) + "."},
		{"hyphenated long word", "pre-alpha-beta-gamma-delta-epsilon-zeta-eta-theta-iota-kappa", 10, 30,
			"pre-alpha-beta-\n" + pad(10) + "gamma-delta-epsilon-\n" + pad(10) + "zeta-eta-theta-iota-\n" + pad(10) + "kappa"},
		{"empty", "", 23, 80, ""},
		{"blank lines", "\n\n", 23, 80, ""},
		{"line endings", "first\r\nsecond\rthird", 5, 80, "first\n" + pad(5) + "second\n" + pad(5) + "third"},
		{"digits and dashes", "version 1-2-3 and 4--5 x--y a-1 1-a ab-cd-ef a-b-cd", 5, 18,
			"version 1-2-3\n" + pad(5) + "and 4--5 x--y\n" + pad(5) + "a-1 1-a ab-\n" + pad(5) + "cd-ef a-b-cd"},
		{"double spaces", "two  spaces  between  words  that  must  wrap  somewhere  here", 5, 30,
			"two  spaces  between\n" + pad(5) + "words  that  must  wrap\n" + pad(5) + "somewhere  here"},
		{"unicode", "Café résumé naïve façade coöperate über-cool señor-niño ünïcödé text here", 5, 30,
			"Café résumé naïve façade\n" + pad(5) + "coöperate über-cool\n" + pad(5) + "señor-niño ünïcödé text\n" + pad(5) + "here"},
		{"full line before long word", "well-known  ab-1cq-,https://example.org/a/long/path-q:e-mailx-rayc", 5, 12,
			"well-\n" + pad(5) + "known\n" + pad(5) + "ab-1cq-\n" + pad(5) + ",https:\n" + pad(5) + "//examp\n" + pad(5) + "..."},
		// Python never returns here (the indent is wider than the line and
		// the text starts with whitespace); the Go port drops the spaces.
		{"leading space narrower than indent", "  ab", 10, 5, "a\n" + pad(10) + "b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := wrapRecordValue(tc.value, tc.indent, tc.width); got != tc.want {
				t.Errorf("wrapRecordValue:\n got  %q\n want %q", got, tc.want)
			}
		})
	}
}

func TestWriteRecord(t *testing.T) {
	t.Setenv("COLUMNS", "60")
	var buf bytes.Buffer
	err := WriteRecord(&buf, []RecordField{
		{Name: "Group ID", Value: "d3974728-6458-11e4-b72d-123139141556"},
		{Name: "Description", Value: "The finest in machines that go 'ping!' and 'whomp!' and 'bzzt!'", Wrap: true},
		{Name: "Membership Visibility", Value: "managers"},
		{Name: "Unwrapped", Value: "The finest in machines that go 'ping!' and 'whomp!' and 'bzzt!'"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "Group ID:              d3974728-6458-11e4-b72d-123139141556\n" +
		"Description:           The finest in machines that go\n" +
		"                       'ping!' and 'whomp!' and 'bzzt!'\n" +
		"Membership Visibility: managers\n" +
		"Unwrapped:             The finest in machines that go 'ping!' and 'whomp!' and 'bzzt!'\n"
	if got := buf.String(); got != want {
		t.Errorf("WriteRecord:\n got  %q\n want %q", got, want)
	}
}

func TestRecordContentWidth(t *testing.T) {
	origCols := terminalColumns
	t.Cleanup(func() { terminalColumns = origCols })
	cases := []struct {
		columns  string
		terminal int
		want     int
	}{
		{"", 0, 80},
		{"", 99, 99},
		{"", 150, 120},
		{"120", 40, 96},
		{"0", 72, 72},
		{"junk", 0, 80},
	}
	for _, tc := range cases {
		t.Setenv("COLUMNS", tc.columns)
		terminalColumns = func(io.Writer) int { return tc.terminal }
		if got := recordContentWidth(io.Discard); got != tc.want {
			t.Errorf("COLUMNS=%q terminal=%d: width %d, want %d", tc.columns, tc.terminal, got, tc.want)
		}
	}
}
