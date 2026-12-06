// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// RecordField is one "Name: value" line of a record, as a Python CLI
// termio.Field renders in RECORD text mode. Wrap marks a field whose value
// may wrap (the Python field's wrap_enabled).
type RecordField struct {
	Name  string
	Value string
	Wrap  bool
}

// maxWrappedLines is the number of wrapped lines a Wrap field keeps before
// the rest is replaced by "...".
const maxWrappedLines = 5

// WriteRecord prints fields as the Python CLI's RecordPrinter does: each name
// and its colon, padded to the longest name plus two columns, then the value.
// A Wrap field's value is wrapped to the record content width with
// continuation lines indented under the value column, and cut after five
// lines with "...".
func WriteRecord(w io.Writer, fields []RecordField) error {
	keyLen := 0
	for _, f := range fields {
		if n := utf8.RuneCountInString(f.Name); n > keyLen {
			keyLen = n
		}
	}
	keyLen += 2

	width := recordContentWidth(w)
	for _, f := range fields {
		value := f.Value
		if f.Wrap {
			value = wrapRecordValue(value, keyLen, width)
		}
		if _, err := fmt.Fprintln(w, padRight(f.Name+":", keyLen)+value); err != nil {
			return err
		}
	}
	return nil
}

// recordContentWidth returns the width record values wrap to, as the Python
// CLI computes it: a positive COLUMNS wins, otherwise the terminal width,
// otherwise 80. Terminals of 100 columns or more use 80% of their width.
func recordContentWidth(w io.Writer) int {
	cols, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS")))
	if err != nil || cols <= 0 {
		cols = terminalColumns(w)
	}
	if cols <= 0 {
		cols = defaultTerminalColumns
	}
	if cols < 100 {
		return cols
	}
	return int(0.8 * float64(cols))
}

// wrapRecordValue wraps value as the Python RecordPrinter's _wrap_value does:
// each line is wrapped to width with every output line indented by indent
// columns, more than five lines are cut to five plus "...", and the first
// line's indent is dropped (the field name fills it).
func wrapRecordValue(value string, indent, width int) string {
	var lines []string
	for _, line := range splitLines(value) {
		lines = append(lines, wrapText(line, width, indent)...)
	}
	if len(lines) > maxWrappedLines {
		lines = append(lines[:maxWrappedLines], wrapText("...", width, indent)...)
	}
	joined := strings.Join(lines, "\n")
	if len(joined) < indent {
		return ""
	}
	return joined[indent:]
}

// splitLines splits s at line boundaries as Python's str.splitlines does,
// dropping the line breaks and any empty trailing line.
func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\r', '\v', '\f', '\x1c', '\x1d', '\x1e', '\u0085', '\u2028', '\u2029':
			lines = append(lines, s[start:i])
			i += size
			if r == '\r' && i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
		default:
			i += size
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// wrapText wraps text as Python's textwrap.TextWrapper(width=width,
// initial_indent=pad, subsequent_indent=pad).wrap(text) does, where pad is
// indent spaces: tabs are expanded, whitespace becomes spaces, words split at
// whitespace and hyphens, and words longer than a line are broken.
func wrapText(text string, width, indent int) []string {
	chunks := splitChunks(mungeWhitespace(text))
	pad := strings.Repeat(" ", indent)
	lineWidth := width - indent

	var lines []string
	for len(chunks) > 0 {
		// Whitespace at the start of a line is dropped, except at the very
		// start of the text.
		if len(lines) > 0 && isBlank(chunks[0]) {
			chunks = chunks[1:]
		}

		var cur [][]rune
		curLen := 0
		for len(chunks) > 0 && curLen+len(chunks[0]) <= lineWidth {
			curLen += len(chunks[0])
			cur = append(cur, chunks[0])
			chunks = chunks[1:]
		}

		// The next chunk is too long for any line: break it, if this line
		// has room left.
		spaceLeft := 1
		if lineWidth >= 1 {
			spaceLeft = lineWidth - curLen
		}
		if len(chunks) > 0 && len(chunks[0]) > lineWidth && spaceLeft > 0 {
			chunk := chunks[0]
			end := spaceLeft
			if len(chunk) > spaceLeft {
				if h := lastHyphen(chunk[:spaceLeft]); h > 0 && hasNonHyphen(chunk[:h]) {
					end = h + 1
				}
			}
			cur = append(cur, chunk[:end])
			if end < len(chunk) {
				chunks[0] = chunk[end:]
			} else {
				// Only when the indent is wider than the line. Python keeps
				// the empty rest and, at the start of the text, never
				// finishes; drop it instead.
				chunks = chunks[1:]
			}
		}

		// Whitespace at the end of a line is dropped.
		if len(cur) > 0 && isBlank(cur[len(cur)-1]) {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			var b strings.Builder
			b.WriteString(pad)
			for _, c := range cur {
				b.WriteString(string(c))
			}
			lines = append(lines, b.String())
		}
	}
	return lines
}

// mungeWhitespace expands tabs to 8-column stops and turns the other ASCII
// whitespace characters into spaces, as TextWrapper does before splitting.
func mungeWhitespace(text string) []rune {
	var out []rune
	col := 0
	for _, r := range text {
		switch r {
		case '\t':
			n := 8 - col%8
			for i := 0; i < n; i++ {
				out = append(out, ' ')
			}
			col += n
		case '\n', '\r':
			out = append(out, ' ')
			col = 0
		case '\v', '\f':
			out = append(out, ' ')
			col++
		default:
			out = append(out, r)
			col++
		}
	}
	return out
}

// splitChunks splits text into TextWrapper's chunks: runs of whitespace,
// em-dashes between words, and words, which break after a hyphen between
// letters (e.g. "well-" "known").
func splitChunks(text []rune) [][]rune {
	var chunks [][]rune
	for p := 0; p < len(text); {
		end := chunkEnd(text, p)
		chunks = append(chunks, text[p:end])
		p = end
	}
	return chunks
}

// chunkEnd returns the end of the chunk starting at p, following the
// alternatives of Python's TextWrapper.wordsep_re in order.
func chunkEnd(text []rune, p int) int {
	n := len(text)
	if isWrapSpace(text[p]) {
		e := p
		for e < n && isWrapSpace(text[e]) {
			e++
		}
		return e
	}
	// An em-dash (two or more hyphens) between words is a chunk of its own.
	if p > 0 && isWordPunct(text[p-1]) {
		if e := hyphenRunEnd(text, p); e-p >= 2 && e < n && isWordChar(text[e]) {
			return e
		}
	}
	// A word ends after a hyphen that joins letters, at whitespace or the end
	// of the text, or before an em-dash.
	for q := p + 1; ; q++ {
		if q < n && text[q] == '-' && hyphenJoinsLetters(text, q) {
			return q + 1
		}
		if q >= n || isWrapSpace(text[q]) {
			return q
		}
		if isWordPunct(text[q-1]) {
			if e := hyphenRunEnd(text, q); e-q >= 2 && e < n && isWordChar(text[e]) {
				return q
			}
		}
	}
}

// hyphenJoinsLetters reports whether the hyphen at text[q] is a place to
// break a hyphenated word: preceded by two letters (or letter, hyphen,
// letter) and followed by two letters (optionally hyphen-separated).
func hyphenJoinsLetters(text []rune, q int) bool {
	at := func(i int) rune {
		if i < 0 || i >= len(text) {
			return 0
		}
		return text[i]
	}
	before := (isLetter(at(q-2)) && isLetter(at(q-1))) ||
		(isLetter(at(q-3)) && at(q-2) == '-' && isLetter(at(q-1)))
	after := isLetter(at(q+1)) &&
		(isLetter(at(q+2)) || (at(q+2) == '-' && isLetter(at(q+3))))
	return before && after
}

// hyphenRunEnd returns the index after the run of hyphens starting at p.
func hyphenRunEnd(text []rune, p int) int {
	for p < len(text) && text[p] == '-' {
		p++
	}
	return p
}

// lastHyphen returns the index of the last hyphen in s, or -1.
func lastHyphen(s []rune) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '-' {
			return i
		}
	}
	return -1
}

// hasNonHyphen reports whether s holds anything other than hyphens.
func hasNonHyphen(s []rune) bool {
	for _, r := range s {
		if r != '-' {
			return true
		}
	}
	return false
}

// isBlank reports whether chunk is all whitespace.
func isBlank(chunk []rune) bool {
	for _, r := range chunk {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// isWrapSpace reports whether r is one of TextWrapper's whitespace
// characters (ASCII whitespace only).
func isWrapSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

// isWordChar matches Python's \w.
func isWordChar(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// isLetter matches TextWrapper's letter class, [^\d\W].
func isLetter(r rune) bool { return isWordChar(r) && !unicode.IsDigit(r) }

// isWordPunct matches TextWrapper's word_punct class, [\w!"'&.,?].
func isWordPunct(r rune) bool {
	return isWordChar(r) || strings.ContainsRune(`!"'&.,?`, r)
}
