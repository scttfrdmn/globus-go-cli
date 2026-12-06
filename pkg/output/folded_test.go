// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

// collectionRow mimics the rows printed by `globus collection list`.
type collectionRow struct {
	ID             string
	DisplayName    string
	Type           string
	StorageGateway string
	Public         bool
}

var collectionHeaders = []string{"ID", "DisplayName", "Type", "StorageGateway", "Public"}

var collectionRows = []collectionRow{
	{"aaaaaaaa-1111-2222-3333-444444444444", "My Collection", "mapped", "bbbbbbbb-1111-2222-3333-444444444444", true},
	{"cccccccc-1111-2222-3333-444444444444", "Guest", "guest", "dddddddd-1111-2222-3333-444444444444", false},
}

// unfoldedCollection is the formatter's text output for collectionRows when
// the table is not folded: Python's FoldedTablePrinter layout, cells padded
// and joined with " | " under a "-+-" rule.
const unfoldedCollection = "ID                                   | DisplayName   | Type   | StorageGateway                       | Public\n" +
	"-------------------------------------+---------------+--------+--------------------------------------+-------\n" +
	"aaaaaaaa-1111-2222-3333-444444444444 | My Collection | mapped | bbbbbbbb-1111-2222-3333-444444444444 | true  \n" +
	"cccccccc-1111-2222-3333-444444444444 | Guest         | guest  | dddddddd-1111-2222-3333-444444444444 | false \n"

// plainCollection is the output with folding disabled (GLOBUS_CLI_FOLD_TABLES
// false): Python's TablePrinter, whose rule is joined with " | ". Generated
// with Python's ljust/join logic from globus-cli 3.45.0's table printers.
const plainCollection = "ID                                   | DisplayName   | Type   | StorageGateway                       | Public\n" +
	"------------------------------------ | ------------- | ------ | ------------------------------------ | ------\n" +
	"aaaaaaaa-1111-2222-3333-444444444444 | My Collection | mapped | bbbbbbbb-1111-2222-3333-444444444444 | true  \n" +
	"cccccccc-1111-2222-3333-444444444444 | Guest         | guest  | dddddddd-1111-2222-3333-444444444444 | false \n"

var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// fakeTerminal describes the simulated environment for one test.
type fakeTerminal struct {
	// stdout reports whether the formatter's writer is a terminal.
	stdout bool
	// columns is the terminal width (ignored unless stdout is a terminal).
	columns int
	// stdin reports whether standard input is a terminal.
	stdin bool
}

// useTerminal replaces the terminal probes for the duration of the test.
func useTerminal(t *testing.T, ft fakeTerminal) {
	t.Helper()
	origIsTerminal, origColumns, origStdin := isTerminal, terminalColumns, stdinIsTerminal
	t.Cleanup(func() {
		isTerminal, terminalColumns, stdinIsTerminal = origIsTerminal, origColumns, origStdin
	})
	isTerminal = func(io.Writer) bool { return ft.stdout }
	terminalColumns = func(io.Writer) int {
		if ft.stdout {
			return ft.columns
		}
		return 0
	}
	stdinIsTerminal = func() bool { return ft.stdin }
}

// clearTableEnv unsets every environment variable that affects table layout,
// restoring them when the test ends.
func clearTableEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{FoldTablesEnvVar, interactiveEnvVar, "COLUMNS", "PS1"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
}

// render formats data with the given format and returns the output.
func render(t *testing.T, format string, data interface{}, headers []string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := NewFormatter(format, &buf).FormatOutput(data, headers); err != nil {
		t.Fatalf("FormatOutput(%s) returned error: %v", format, err)
	}
	return buf.String()
}

func TestFoldTablesForcedOn(t *testing.T) {
	for _, value := range []string{"1", "true", "YES", "on"} {
		t.Run(value, func(t *testing.T) {
			clearTableEnv(t)
			t.Setenv(FoldTablesEnvVar, value)
			useTerminal(t, fakeTerminal{stdout: false})
			// Forcing folding skips interactive-terminal detection entirely.
			stdinIsTerminal = func() bool {
				t.Error("stdin was probed although folding was forced")
				return false
			}

			// Not a terminal, so the width is 80 and the table folds in thirds.
			if got := render(t, "text", collectionRows, collectionHeaders); got != goldenFoldedThirds {
				t.Errorf("forced folding output mismatch\ngot:\n%s\nwant:\n%s", got, goldenFoldedThirds)
			}
		})
	}
}

func TestFoldTablesForcedOff(t *testing.T) {
	for _, value := range []string{"0", "false", "No", "off"} {
		t.Run(value, func(t *testing.T) {
			clearTableEnv(t)
			t.Setenv(FoldTablesEnvVar, value)
			// A narrow interactive terminal would fold, and bold the header.
			useTerminal(t, fakeTerminal{stdout: true, columns: 40, stdin: true})

			if got := render(t, "text", collectionRows, collectionHeaders); got != plainCollection {
				t.Errorf("disabled folding changed the output\ngot:\n%q\nwant:\n%q", got, plainCollection)
			}
		})
	}
}

func TestFoldTablesNarrowTTY(t *testing.T) {
	tests := []struct {
		name    string
		columns int
		want    string
	}{
		// 100 columns gives a 90-column content width: fold in halves.
		{"halves", 100, goldenFoldedHalves},
		// 80 columns: halves are too wide (88), thirds fit.
		{"thirds", 80, goldenFoldedThirds},
		// 40 columns: only a single stacked column fits.
		{"single column", 40, goldenFoldedSingleColumn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearTableEnv(t)
			useTerminal(t, fakeTerminal{stdout: true, columns: tt.columns, stdin: true})

			got := render(t, "text", collectionRows, collectionHeaders)
			if plain := ansiPattern.ReplaceAllString(got, ""); plain != tt.want {
				t.Errorf("folded output mismatch\ngot:\n%s\nwant:\n%s", plain, tt.want)
			}

			// The header (everything above the ╞ rule) is bold; the data is not.
			header, body, ok := strings.Cut(got, "╞")
			if !ok {
				t.Fatalf("no header separator in output:\n%s", got)
			}
			if !strings.Contains(header, ansiBold+"ID") {
				t.Errorf("header is not bold:\n%q", header)
			}
			if strings.Contains(body, "\x1b[") {
				t.Errorf("data rows contain escape codes:\n%q", body)
			}
		})
	}
}

func TestFoldTablesWideTTY(t *testing.T) {
	clearTableEnv(t)
	useTerminal(t, fakeTerminal{stdout: true, columns: 200, stdin: true})

	// The table fits, so it keeps the usual layout, with a bold header.
	// As Python's FoldedTablePrinter, each header cell is padded inside the
	// bold escapes.
	want := ansiBold + "ID                                  " + ansiReset + " | " +
		ansiBold + "DisplayName  " + ansiReset + " | " +
		ansiBold + "Type  " + ansiReset + " | " +
		ansiBold + "StorageGateway                      " + ansiReset + " | " +
		ansiBold + "Public" + ansiReset + "\n" +
		strings.SplitN(unfoldedCollection, "\n", 2)[1]

	if got := render(t, "text", collectionRows, collectionHeaders); got != want {
		t.Errorf("wide terminal output mismatch\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestFoldTablesNonTTY(t *testing.T) {
	clearTableEnv(t)
	// Interactive stdin, but stdout is piped: never fold or style by default.
	useTerminal(t, fakeTerminal{stdout: false, stdin: true})
	t.Setenv("COLUMNS", "40")

	if got := render(t, "text", collectionRows, collectionHeaders); got != unfoldedCollection {
		t.Errorf("non-terminal output changed\ngot:\n%q\nwant:\n%q", got, unfoldedCollection)
	}
	if got, want := render(t, "text", collectionRows[0], collectionHeaders),
		strings.Join(strings.Split(unfoldedCollection, "\n")[:3], "\n")+"\n"; got != want {
		t.Errorf("non-terminal struct output changed\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestFoldTablesNonTTYIs80Columns(t *testing.T) {
	clearTableEnv(t)
	t.Setenv(FoldTablesEnvVar, "1")
	// Use the real terminal probes: a bytes.Buffer is not a terminal.

	type row struct{ A, B string }
	headers := []string{"A", "B"}

	// 40 + 3 + 37 = 80 columns: fits.
	fits := []row{{strings.Repeat("x", 40), strings.Repeat("y", 37)}}
	want := "A" + strings.Repeat(" ", 39) + " | B" + strings.Repeat(" ", 36) + "\n" +
		strings.Repeat("-", 41) + "+" + strings.Repeat("-", 38) + "\n" +
		fits[0].A + " | " + fits[0].B + "\n"
	if got := render(t, "text", fits, headers); got != want {
		t.Errorf("80-column table was altered\ngot:\n%q\nwant:\n%q", got, want)
	}

	// 81 columns: folds into a single stacked column.
	tooWide := []row{{strings.Repeat("x", 40), strings.Repeat("y", 38)}}
	if got := render(t, "text", tooWide, headers); !strings.HasPrefix(got, "╒") {
		t.Errorf("81-column table did not fold:\n%s", got)
	}
}

func TestFoldTablesNonInteractiveTTY(t *testing.T) {
	tests := []struct {
		name     string
		stdin    bool
		env      map[string]string
		wantFold bool
	}{
		{"no interactive signal", false, nil, false},
		{"stdin terminal", true, nil, true},
		{"PS1 set", false, map[string]string{"PS1": "$ "}, true},
		{"GLOBUS_CLI_INTERACTIVE true", false, map[string]string{interactiveEnvVar: "true"}, true},
		{"GLOBUS_CLI_INTERACTIVE false", true, map[string]string{interactiveEnvVar: "0"}, false},
		{"GLOBUS_CLI_INTERACTIVE invalid", true, map[string]string{interactiveEnvVar: "maybe"}, true},
		{"GLOBUS_CLI_FOLD_TABLES invalid", true, map[string]string{FoldTablesEnvVar: "maybe"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearTableEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			useTerminal(t, fakeTerminal{stdout: true, columns: 40, stdin: tt.stdin})

			got := render(t, "text", collectionRows, collectionHeaders)
			if folded := strings.HasPrefix(got, "╒"); folded != tt.wantFold {
				t.Errorf("folded = %v, want %v; output:\n%s", folded, tt.wantFold, got)
			}
			// Headers are bold on a terminal whether or not the table folds.
			if !strings.Contains(got, ansiBold+"ID") {
				t.Errorf("header is not bold on a terminal:\n%q", got)
			}
		})
	}
}

func TestFoldTablesBoldOnlyOnTTY(t *testing.T) {
	tests := []struct {
		name     string
		fold     string
		tty      bool
		columns  int
		wantBold bool
	}{
		{"terminal, folded", "", true, 40, true},
		{"terminal, unfolded", "", true, 200, true},
		{"terminal, folding disabled", "0", true, 40, false},
		{"pipe, folding forced", "1", false, 0, false},
		{"pipe, default", "", false, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearTableEnv(t)
			if tt.fold != "" {
				t.Setenv(FoldTablesEnvVar, tt.fold)
			}
			useTerminal(t, fakeTerminal{stdout: tt.tty, columns: tt.columns, stdin: true})

			got := render(t, "text", collectionRows, collectionHeaders)
			if bold := strings.Contains(got, ansiBold); bold != tt.wantBold {
				t.Errorf("bold = %v, want %v; output:\n%q", bold, tt.wantBold, got)
			}
		})
	}
}

func TestFoldedEmptyTable(t *testing.T) {
	clearTableEnv(t)
	t.Setenv(FoldTablesEnvVar, "1")
	// COLUMNS overrides the 80-column fallback, as in Python.
	t.Setenv("COLUMNS", "40")
	useTerminal(t, fakeTerminal{stdout: false})

	if got := render(t, "text", []collectionRow{}, collectionHeaders); got != goldenFoldedEmpty {
		t.Errorf("empty folded table mismatch\ngot:\n%s\nwant:\n%s", got, goldenFoldedEmpty)
	}
}

func TestFoldTablesOtherFormatsUnchanged(t *testing.T) {
	baseline := map[string]string{}
	t.Run("baseline", func(t *testing.T) {
		clearTableEnv(t)
		t.Setenv(FoldTablesEnvVar, "0")
		for _, format := range []string{"json", "csv", "unix"} {
			baseline[format] = render(t, format, collectionRows, collectionHeaders)
		}
	})

	clearTableEnv(t)
	t.Setenv(FoldTablesEnvVar, "1")
	useTerminal(t, fakeTerminal{stdout: true, columns: 40, stdin: true})
	for _, format := range []string{"json", "csv", "unix"} {
		if got := render(t, format, collectionRows, collectionHeaders); got != baseline[format] {
			t.Errorf("%s output changed on a narrow terminal\ngot:\n%s\nwant:\n%s", format, got, baseline[format])
		}
	}
}

func TestContentWidth(t *testing.T) {
	tests := []struct {
		name    string
		columns int
		env     string
		want    int
	}{
		{"not a terminal", 0, "", 80},
		{"narrow terminal", 60, "", 60},
		{"just under 88", 87, "", 87},
		{"88 uses 90 percent", 88, "", 79},
		{"wide terminal", 200, "", 180},
		{"COLUMNS overrides terminal", 200, "60", 60},
		{"COLUMNS applies without terminal", 0, "120", 108},
		{"invalid COLUMNS ignored", 70, "wide", 70},
		{"zero COLUMNS ignored", 70, "0", 70},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearTableEnv(t)
			if tt.env != "" {
				t.Setenv("COLUMNS", tt.env)
			}
			useTerminal(t, fakeTerminal{stdout: tt.columns > 0, columns: tt.columns})
			if got := contentWidth(io.Discard); got != tt.want {
				t.Errorf("contentWidth() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestContentWidthRealProbes(t *testing.T) {
	clearTableEnv(t)
	if got := contentWidth(&bytes.Buffer{}); got != 80 {
		t.Errorf("contentWidth(buffer) = %d, want 80", got)
	}
	if isTerminal(&bytes.Buffer{}) {
		t.Error("a bytes.Buffer reported as a terminal")
	}
}

func TestParseBoolEnv(t *testing.T) {
	tests := []struct {
		in        string
		value, ok bool
	}{
		{"1", true, true}, {"y", true, true}, {"Yes", true, true}, {"t", true, true},
		{"TRUE", true, true}, {"on", true, true},
		{"0", false, true}, {"n", false, true}, {"no", false, true}, {"f", false, true},
		{"False", false, true}, {"OFF", false, true},
		{"", false, false}, {"2", false, false}, {" 1", false, false}, {"maybe", false, false},
	}
	for _, tt := range tests {
		value, ok := parseBoolEnv(tt.in)
		if value != tt.value || ok != tt.ok {
			t.Errorf("parseBoolEnv(%q) = (%v, %v), want (%v, %v)", tt.in, value, ok, tt.value, tt.ok)
		}
	}
}

func TestDashedLine(t *testing.T) {
	for width, want := range []string{"", " ", "  ", " ─ ", " ─  ", " ─ ─ ", " ─ ─  "} {
		if got := dashedLine(width); got != want {
			t.Errorf("dashedLine(%d) = %q, want %q", width, got, want)
		}
	}
}

func TestFoldRowOrder(t *testing.T) {
	row := foldRow{grid: [][]string{{"1", "2", "3", "4", "5"}}}
	got := row.fold(2).grid
	want := [][]string{{"1", "3", "5"}, {"2", "4"}}
	if len(got) != len(want) || strings.Join(got[0], ",") != strings.Join(want[0], ",") ||
		strings.Join(got[1], ",") != strings.Join(want[1], ",") {
		t.Errorf("fold(2) = %v, want %v", got, want)
	}
}

func TestFoldedBoldHeaderMatchesPython(t *testing.T) {
	// Python 3.45.0: RowTable.from_data(...).fold_rows(2).header_row.serialize(
	// widths, bold=True) for fields ID, DisplayName, Type and one row.
	table := newFoldTable(
		[]string{"ID", "DisplayName", "Type"},
		[][]string{{"abc", "d", "t"}},
	).foldRows(2)
	want := "│ \x1b[1mID         \x1b[0m ╎ \x1b[1mType\x1b[0m │\n" +
		"├─ ─ ─ ─ ─ ─ ─┼─ ─  ─┤\n" +
		"│ \x1b[1mDisplayName\x1b[0m ╎      │"
	if got := table.rows[0].serialize(table.columnWidths(), true); got != want {
		t.Errorf("bold folded header mismatch\ngot:  %q\nwant: %q", got, want)
	}
}

func TestFoldedUnicodeWidth(t *testing.T) {
	// Widths count characters, not bytes, as Python's len() does.
	table := newFoldTable([]string{"Héllo", "B"}, [][]string{{"ünï", strings.Repeat("y", 30)}})
	if got := table.width(); got != 5+3+30 {
		t.Errorf("width() = %d, want %d", got, 38)
	}
	var buf bytes.Buffer
	if err := table.fitToWidth(20).writeFolded(&buf, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "│ Héllo                          │\n") {
		t.Errorf("unicode cell padded incorrectly:\n%s", buf.String())
	}
}

// Golden folded tables, generated by the Python globus-cli 3.45.0
// FoldedTablePrinter from collectionRows (headers collectionHeaders).
const (
	goldenFoldedHalves = `╒══════════════════════════════════════╤══════════════════════════════════════╤════════╕
│ ID                                   ╎ Type                                 ╎ Public │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─  ─┤
│ DisplayName                          ╎ StorageGateway                       ╎        │
╞══════════════════════════════════════╪══════════════════════════════════════╪════════╡
│ aaaaaaaa-1111-2222-3333-444444444444 ╎ mapped                               ╎ true   │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─  ─┤
│ My Collection                        ╎ bbbbbbbb-1111-2222-3333-444444444444 ╎        │
├──────────────────────────────────────┼──────────────────────────────────────┼────────┤
│ cccccccc-1111-2222-3333-444444444444 ╎ guest                                ╎ false  │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─  ─┤
│ Guest                                ╎ dddddddd-1111-2222-3333-444444444444 ╎        │
└──────────────────────────────────────┴──────────────────────────────────────┴────────┘
`
	goldenFoldedThirds = `╒══════════════════════════════════════╤══════════════════════════════════════╕
│ ID                                   ╎ StorageGateway                       │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ DisplayName                          ╎ Public                               │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ Type                                 ╎                                      │
╞══════════════════════════════════════╪══════════════════════════════════════╡
│ aaaaaaaa-1111-2222-3333-444444444444 ╎ bbbbbbbb-1111-2222-3333-444444444444 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ My Collection                        ╎ true                                 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ mapped                               ╎                                      │
├──────────────────────────────────────┼──────────────────────────────────────┤
│ cccccccc-1111-2222-3333-444444444444 ╎ dddddddd-1111-2222-3333-444444444444 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ Guest                                ╎ false                                │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┼─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ guest                                ╎                                      │
└──────────────────────────────────────┴──────────────────────────────────────┘
`
	goldenFoldedSingleColumn = `╒══════════════════════════════════════╕
│ ID                                   │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ DisplayName                          │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ Type                                 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ StorageGateway                       │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ Public                               │
╞══════════════════════════════════════╡
│ aaaaaaaa-1111-2222-3333-444444444444 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ My Collection                        │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ mapped                               │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ bbbbbbbb-1111-2222-3333-444444444444 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ true                                 │
├──────────────────────────────────────┤
│ cccccccc-1111-2222-3333-444444444444 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ Guest                                │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ guest                                │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ dddddddd-1111-2222-3333-444444444444 │
├─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─  ─┤
│ false                                │
└──────────────────────────────────────┘
`
	goldenFoldedEmpty = `╒═════════════╤════════════════╕
│ ID          ╎ StorageGateway │
├─ ─ ─ ─ ─ ─ ─┼─ ─ ─ ─ ─ ─ ─  ─┤
│ DisplayName ╎ Public         │
├─ ─ ─ ─ ─ ─ ─┼─ ─ ─ ─ ─ ─ ─  ─┤
│ Type        ╎                │
╞═════════════╪════════════════╡
└─────────────┴────────────────┘
`
)

// TestTextTableUnsupportedData covers data that is not a table: the header
// and rule are still printed, then the error is returned; with no headers
// nothing is printed.
func TestTextTableUnsupportedData(t *testing.T) {
	clearTableEnv(t)
	useTerminal(t, fakeTerminal{stdout: false})

	var buf bytes.Buffer
	err := NewFormatter("text", &buf).FormatOutput(42, []string{"ID", "Name"})
	if err == nil {
		t.Fatal("expected an error for unsupported data")
	}
	if want := "ID | Name\n---+-----\n"; buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}

	buf.Reset()
	if err := NewFormatter("text", &buf).FormatOutput(42, nil); err == nil {
		t.Fatal("expected an error for unsupported data without headers")
	}
	if buf.Len() != 0 {
		t.Errorf("expected no output without headers, got %q", buf.String())
	}
}
