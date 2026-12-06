// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"strings"
	"testing"
)

var identityHeaders = []string{"Username", "Name", "ID", "Email"}

var identityRows = [][]string{
	{"alice@globusid.org", "Alice", "ae2a1750-d274-11e5-b867-e3b7d1e8fa3d", "alice@example.org"},
	{"0000-0002-1825-0097@orcid.org", "Alice A.", "b5a7ea22-6f0b-4b3b-a1a9-1c6dbf2f8a3e", "None"},
}

func printTable(t *testing.T, headers []string, rows [][]string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := PrintTable(&buf, headers, rows); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestPrintTableUnfolded is Python's FoldedTablePrinter when it does not fold
// (the default for a pipe): " | " between cells and a "-+-" header rule.
func TestPrintTableUnfolded(t *testing.T) {
	clearTableEnv(t)
	useTerminal(t, fakeTerminal{stdout: false, stdin: true})

	want := "" +
		"Username                      | Name     | ID                                   | Email            \n" +
		"------------------------------+----------+--------------------------------------+------------------\n" +
		"alice@globusid.org            | Alice    | ae2a1750-d274-11e5-b867-e3b7d1e8fa3d | alice@example.org\n" +
		"0000-0002-1825-0097@orcid.org | Alice A. | b5a7ea22-6f0b-4b3b-a1a9-1c6dbf2f8a3e | None             \n"
	if got := printTable(t, identityHeaders, identityRows); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}

	// An empty table still prints its header and rule.
	if got := printTable(t, []string{"A", "Bee"}, nil); got != "A | Bee\n--+----\n" {
		t.Errorf("empty table: %q", got)
	}
}

// TestPrintTableFoldingDisabled is Python's plain TablePrinter, used when
// GLOBUS_CLI_FOLD_TABLES is false: its rule is joined with " | ".
func TestPrintTableFoldingDisabled(t *testing.T) {
	clearTableEnv(t)
	t.Setenv(FoldTablesEnvVar, "0")
	useTerminal(t, fakeTerminal{stdout: true, columns: 40, stdin: true})

	got := printTable(t, []string{"A", "Bee"}, [][]string{{"x", "y"}})
	if got != "A | Bee\n- | ---\nx | y  \n" {
		t.Errorf("got %q", got)
	}
}

// TestPrintTableFoldsOnNarrowTerminal folds like the formatter's tables.
func TestPrintTableFoldsOnNarrowTerminal(t *testing.T) {
	clearTableEnv(t)
	useTerminal(t, fakeTerminal{stdout: true, columns: 60, stdin: true})

	got := ansiPattern.ReplaceAllString(printTable(t, identityHeaders, identityRows), "")
	if !strings.HasPrefix(got, "╒═") || !strings.Contains(got, "╞═") || !strings.HasSuffix(got, "─┘\n") {
		t.Errorf("expected a folded table, got:\n%s", got)
	}
}

func TestPrintCommandHint(t *testing.T) {
	clearTableEnv(t)
	var stdout, stderr bytes.Buffer

	useTerminal(t, fakeTerminal{stdout: false, stdin: true})
	PrintCommandHint(&stdout, &stderr, "see\n  globus session show\n")
	if stderr.Len() != 0 {
		t.Errorf("no hint expected without terminals, got %q", stderr.String())
	}

	useTerminal(t, fakeTerminal{stdout: true, stdin: true})
	PrintCommandHint(&stdout, &stderr, "see\n  globus session show\n")
	if got := stderr.String(); got != "\x1b[33msee\n  globus session show\n\x1b[0m\n" || stdout.Len() != 0 {
		t.Errorf("hint %q, stdout %q", got, stdout.String())
	}
}
