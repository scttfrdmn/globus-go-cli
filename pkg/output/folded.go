// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"
)

// Folded table output, ported from the Python globus-cli (3.42.0, refined in
// 3.43.0; globus_cli/termio/printers/folded_table_printer.py).
//
// When a text table would be wider than the terminal, each row's cells are
// folded into stacked sub-rows and drawn with box characters. The decision
// rules, layout and width computation mirror the Python printer. When a table
// is not folded, the formatter's existing tabwriter layout is used unchanged.

// FoldTablesEnvVar is the environment variable that controls table folding.
// A true value ("1", "true", "yes", "on", ...) forces folding on and skips
// terminal detection; a false value ("0", "false", "no", "off", ...) disables
// folding and header styling. Unset or unrecognized values auto-detect.
const FoldTablesEnvVar = "GLOBUS_CLI_FOLD_TABLES"

// interactiveEnvVar overrides interactive-terminal detection, as in the Python
// CLI's GLOBUS_CLI_INTERACTIVE.
const interactiveEnvVar = "GLOBUS_CLI_INTERACTIVE"

// defaultTerminalColumns is the width assumed when the output is not a
// terminal or its size cannot be read (Python's shutil fallback).
const defaultTerminalColumns = 80

const (
	ansiBold  = "\x1b[1m"
	ansiReset = "\x1b[0m"
)

// The terminal probes are package variables so tests can simulate terminals.
var (
	// isTerminal reports whether w is attached to a terminal.
	isTerminal = func(w io.Writer) bool {
		fd, ok := writerFd(w)
		return ok && term.IsTerminal(fd)
	}
	// terminalColumns returns the column count of the terminal behind w, or 0
	// if w is not a terminal or its size is unavailable.
	terminalColumns = func(w io.Writer) int {
		fd, ok := writerFd(w)
		if !ok {
			return 0
		}
		cols, _, err := term.GetSize(fd)
		if err != nil {
			return 0
		}
		return cols
	}
	// stdinIsTerminal reports whether standard input is a terminal.
	stdinIsTerminal = func() bool {
		return term.IsTerminal(int(os.Stdin.Fd()))
	}
)

// writerFd returns the file descriptor behind w, if it has one.
func writerFd(w io.Writer) (int, bool) {
	f, ok := w.(interface{ Fd() uintptr })
	if !ok {
		return 0, false
	}
	return int(f.Fd()), true
}

// parseBoolEnv parses a boolean the way the Python CLI's str2bool does. The
// second result is false if the value is not a recognized boolean.
func parseBoolEnv(v string) (value, ok bool) {
	switch strings.ToLower(v) {
	case "y", "yes", "t", "true", "on", "1":
		return true, true
	case "n", "no", "f", "false", "off", "0":
		return false, true
	default:
		return false, false
	}
}

// termIsInteractive mirrors the Python CLI's term_is_interactive:
// GLOBUS_CLI_INTERACTIVE wins, then a terminal on stdin, then a PS1 variable.
func termIsInteractive() bool {
	if v, set := os.LookupEnv(interactiveEnvVar); set {
		if interactive, ok := parseBoolEnv(v); ok {
			return interactive
		}
	}
	if stdinIsTerminal() {
		return true
	}
	_, ps1 := os.LookupEnv("PS1")
	return ps1
}

// contentWidth returns the width tables must fit in, as Python computes it: a
// positive COLUMNS wins, otherwise the terminal width, otherwise 80. Wide
// terminals (88 columns or more) use 90% of their width.
func contentWidth(w io.Writer) int {
	cols, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS")))
	if err != nil || cols <= 0 {
		cols = terminalColumns(w)
	}
	if cols <= 0 {
		cols = defaultTerminalColumns
	}
	if cols < 88 {
		return cols
	}
	return int(0.9 * float64(cols))
}

// tableStyle describes how a text table should be rendered.
type tableStyle struct {
	// fold allows the table to be folded if it does not fit in width.
	fold bool
	// width is the content width used for folding decisions.
	width int
	// bold renders header cells in bold.
	bold bool
}

// textTableStyle resolves table folding and header styling for output to w,
// following the Python CLI: GLOBUS_CLI_FOLD_TABLES=false disables both; true
// forces folding without terminal detection; otherwise folding requires an
// interactive terminal. Headers are bold whenever w is a terminal.
func textTableStyle(w io.Writer) tableStyle {
	forced, forcedSet := parseBoolEnv(os.Getenv(FoldTablesEnvVar))
	if forcedSet && !forced {
		return tableStyle{}
	}

	tty := isTerminal(w)
	style := tableStyle{bold: tty}
	if forcedSet {
		style.fold = true
	} else {
		style.fold = tty && termIsInteractive()
	}
	if style.fold {
		style.width = contentWidth(w)
	}
	return style
}

// foldRow is one semantic table row (the header or a data row). Its grid holds
// one sub-row when unfolded, or several stacked sub-rows when folded.
type foldRow struct {
	grid [][]string
}

// numCols is the number of columns in the row's grid.
func (r foldRow) numCols() int {
	n := 0
	for _, sub := range r.grid {
		n = max(n, len(sub))
	}
	return n
}

// colWidth is the width of column idx as measured in this row.
func (r foldRow) colWidth(idx int) int {
	w := 0
	for _, sub := range r.grid {
		if idx < len(sub) {
			w = max(w, utf8.RuneCountInString(sub[idx]))
		}
	}
	return w
}

// fold stacks the cells of an unfolded row into n sub-rows: cell i goes to
// sub-row i%n, so the first sub-row holds cells 0, n, 2n, ...
func (r foldRow) fold(n int) foldRow {
	cells := r.grid[0]
	grid := make([][]string, n)
	for i, cell := range cells {
		grid[i%n] = append(grid[i%n], cell)
	}
	return foldRow{grid: grid}
}

// serialize renders the row. A single sub-row uses the plain " | " layout;
// stacked sub-rows use box characters with dashed lines between them.
func (r foldRow) serialize(widths []int, bold bool) string {
	if len(r.grid) == 1 {
		return formatSubrow(r.grid[0], widths, "|", "", "", bold)
	}
	intra := separatorLine(widths, sepIntraRow)
	lines := make([]string, 0, 2*len(r.grid)-1)
	for i, sub := range r.grid {
		if i > 0 {
			lines = append(lines, intra)
		}
		lines = append(lines, formatSubrow(sub, widths, "╎", "│ ", " │", bold))
	}
	return strings.Join(lines, "\n")
}

// foldTable holds a table's header row followed by its data rows.
type foldTable struct {
	rows   []foldRow
	folded bool
}

// newFoldTable builds an unfolded table from headers and row values.
func newFoldTable(headers []string, values [][]string) foldTable {
	rows := make([]foldRow, 0, len(values)+1)
	rows = append(rows, foldRow{grid: [][]string{headers}})
	for _, v := range values {
		rows = append(rows, foldRow{grid: [][]string{v}})
	}
	return foldTable{rows: rows}
}

// numColumns is the number of columns, taken from the header row.
func (t foldTable) numColumns() int {
	return t.rows[0].numCols()
}

// columnWidths is the widest cell of each column across all rows.
func (t foldTable) columnWidths() []int {
	widths := make([]int, t.numColumns())
	for i := range widths {
		for _, row := range t.rows {
			widths[i] = max(widths[i], row.colWidth(i))
		}
	}
	return widths
}

// width is the rendered width: the columns, a 3-character separator between
// each pair, and 4 characters of box border when folded.
func (t foldTable) width() int {
	total := 3 * (t.numColumns() - 1)
	for _, w := range t.columnWidths() {
		total += w
	}
	if t.folded {
		total += 4
	}
	return total
}

// foldRows returns a copy of the table with every row folded into n sub-rows.
func (t foldTable) foldRows(n int) foldTable {
	rows := make([]foldRow, len(t.rows))
	for i, row := range t.rows {
		rows[i] = row.fold(n)
	}
	return foldTable{rows: rows, folded: true}
}

// fitToWidth returns the table unchanged if it fits in width; otherwise it
// folds the rows in half, then in thirds, then into a single column, taking
// the first layout that fits.
func (t foldTable) fitToWidth(width int) foldTable {
	if t.width() <= width {
		return t
	}
	for _, n := range []int{2, 3} {
		if folded := t.foldRows(n); folded.width() <= width {
			return folded
		}
	}
	return t.foldRows(t.numColumns())
}

// writeFolded renders a folded table to w.
func (t foldTable) writeFolded(w io.Writer, bold bool) error {
	widths := t.columnWidths()
	lines := []string{
		separatorLine(widths, sepBoxTop),
		t.rows[0].serialize(widths, bold),
		separatorLine(widths, sepBoxHeader),
	}
	content := t.rows[1:]
	for i, row := range content {
		lines = append(lines, row.serialize(widths, false))
		if i < len(content)-1 {
			lines = append(lines, separatorLine(widths, sepBoxRow))
		}
	}
	lines = append(lines, separatorLine(widths, sepBoxBottom))

	_, err := io.WriteString(w, strings.Join(lines, "\n")+"\n")
	return err
}

// PrintTable writes rows under headers exactly as the Python CLI's table text
// mode does, for commands that print fixed columns: cells padded to the column
// width and joined with " | " under a "-+-" rule, folded into a box-drawn grid
// on a narrow interactive terminal. GLOBUS_CLI_FOLD_TABLES=false selects
// Python's plain table printer, whose rule is joined with " | " too.
func PrintTable(w io.Writer, headers []string, rows [][]string) error {
	t := newFoldTable(headers, rows)
	widths := t.columnWidths()
	var lines []string

	if forced, ok := parseBoolEnv(os.Getenv(FoldTablesEnvVar)); ok && !forced {
		rule := make([]string, len(widths))
		for i, width := range widths {
			rule[i] = strings.Repeat("-", width)
		}
		lines = append(lines, t.rows[0].serialize(widths, false), strings.Join(rule, " | "))
	} else {
		style := textTableStyle(w)
		if style.fold {
			if ft := t.fitToWidth(style.width); ft.folded {
				return ft.writeFolded(w, style.bold)
			}
		}
		lines = append(lines, t.rows[0].serialize(widths, style.bold), separatorLine(widths, sepASCIIHeader))
	}
	for _, row := range t.rows[1:] {
		lines = append(lines, row.serialize(widths, false))
	}
	_, err := io.WriteString(w, strings.Join(lines, "\n")+"\n")
	return err
}

// formatSubrow lays out one line of cells, padding each to its column width.
// Missing trailing cells (from uneven folding) are left blank.
func formatSubrow(cells []string, widths []int, sep, leader, trailer string, bold bool) string {
	parts := make([]string, len(widths))
	for i, w := range widths {
		if i >= len(cells) {
			parts[i] = strings.Repeat(" ", w)
			continue
		}
		cell := padRight(cells[i], w)
		if bold {
			cell = ansiBold + cell + ansiReset
		}
		parts[i] = cell
	}
	return leader + strings.Join(parts, " "+sep+" ") + trailer
}

// padRight left-justifies s in a field of width characters.
func padRight(s string, width int) string {
	if n := utf8.RuneCountInString(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// separatorKind identifies a horizontal rule in a folded table.
type separatorKind int

const (
	sepASCIIHeader separatorKind = iota
	sepBoxTop
	sepBoxHeader
	sepBoxRow
	sepIntraRow
	sepBoxBottom
)

// separatorStyle holds the characters used to draw one kind of rule.
type separatorStyle struct {
	fill, leader, trailer, middle string
}

var separatorStyles = map[separatorKind]separatorStyle{
	sepASCIIHeader: {fill: "-", leader: "", trailer: "", middle: "+"},
	sepBoxTop:      {fill: "═", leader: "╒═", trailer: "═╕", middle: "╤"},
	sepBoxHeader:   {fill: "═", leader: "╞═", trailer: "═╡", middle: "╪"},
	sepBoxRow:      {fill: "─", leader: "├─", trailer: "─┤", middle: "┼"},
	sepIntraRow:    {fill: "─", leader: "├─", trailer: "─┤", middle: "┼"},
	sepBoxBottom:   {fill: "─", leader: "└─", trailer: "─┘", middle: "┴"},
}

// separatorLine draws a rule across columns of the given widths. Rules between
// the sub-rows of a single row are dashed; all others are solid.
func separatorLine(widths []int, kind separatorKind) string {
	style := separatorStyles[kind]
	fill := func(w int) string { return strings.Repeat(style.fill, w) }
	if kind == sepIntraRow {
		fill = dashedLine
	}

	var b strings.Builder
	b.WriteString(style.leader)
	for i, w := range widths {
		if i > 0 {
			b.WriteString(style.fill + style.middle + style.fill)
		}
		b.WriteString(fill(w))
	}
	b.WriteString(style.trailer)
	return b.String()
}

// dashedLine draws an alternating " ─" pattern of the given width that always
// ends in a space.
func dashedLine(width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(strings.Repeat(" ─", (width+1)/2))[:width]
	runes[width-1] = ' '
	return string(runes)
}
