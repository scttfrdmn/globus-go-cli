// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package usage

import (
	"strings"
	"unicode/utf8"
)

// wrapText fills text to width as click's wrap_text does (Python's
// textwrap.TextWrapper with replace_whitespace=False): words go on a line,
// after initial on the first and subsequent on the rest, while they fit;
// the whitespace at the start and end of each line after the first is
// dropped; and a word wider than a whole line is cut to fill the line it
// starts on. TextWrapper also breaks words after hyphens; usage metavars
// have none, so this splits at whitespace only.
func wrapText(text string, width int, initial, subsequent string) string {
	chunks := splitChunks(text)
	var lines []string
	for len(chunks) > 0 {
		indent := initial
		if len(lines) > 0 {
			indent = subsequent
		}
		avail := width - utf8.RuneCountInString(indent)
		if len(lines) > 0 && isSpace(chunks[0]) {
			chunks = chunks[1:]
		}
		var line []string
		n := 0
		for len(chunks) > 0 {
			l := utf8.RuneCountInString(chunks[0])
			if n+l > avail {
				break
			}
			line = append(line, chunks[0])
			n += l
			chunks = chunks[1:]
		}
		if len(chunks) > 0 && utf8.RuneCountInString(chunks[0]) > avail {
			// click's TextWrapper._handle_long_word: cut what fits.
			word := []rune(chunks[0])
			cut := max(avail-n, 1)
			line = append(line, string(word[:cut]))
			chunks[0] = string(word[cut:])
		}
		if len(line) > 0 && isSpace(line[len(line)-1]) {
			line = line[:len(line)-1]
		}
		if len(line) > 0 {
			lines = append(lines, indent+strings.Join(line, ""))
		}
	}
	return strings.Join(lines, "\n")
}

// whitespace is the whitespace TextWrapper splits text at.
const whitespace = "\t\n\v\f\r "

// splitChunks splits text into its words and the runs of whitespace
// between them, as TextWrapper splits text without hyphens.
func splitChunks(text string) []string {
	var chunks []string
	start, inSpace := 0, false
	for i, r := range text {
		space := strings.ContainsRune(whitespace, r)
		if i > start && space != inSpace {
			chunks = append(chunks, text[start:i])
			start = i
		}
		inSpace = space
	}
	if start < len(text) {
		chunks = append(chunks, text[start:])
	}
	return chunks
}

// isSpace reports whether chunk is a run of whitespace.
func isSpace(chunk string) bool { return strings.Trim(chunk, whitespace) == "" }
