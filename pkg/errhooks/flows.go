// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package errhooks

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// flowsErrorDoc returns a Flows error document's "error" object, and false
// if it has a non-object "error" (on which the Python hooks fail).
func flowsErrorDoc(doc map[string]interface{}) (map[string]interface{}, bool) {
	v, present := doc["error"]
	if !present {
		return nil, true
	}
	m, ok := v.(map[string]interface{})
	return m, ok
}

// matchFlowsValidation matches a Flows error with code UNPROCESSABLE_ENTITY.
// A document whose "error" is not an object is left to the catch-all hook,
// where the Python hook would fail.
func matchFlowsValidation(_ *hookContext, s *subject) bool {
	if s.api == nil || s.api.class != classFlows || s.api.code == nil || *s.api.code != "UNPROCESSABLE_ENTITY" {
		return false
	}
	_, ok := flowsErrorDoc(s.api.doc)
	return ok
}

// runFlowsValidation is flows_validation_error_hook: the error's
// $.error.message, or when there are several $.error.detail entries (or no
// message) each entry's JSON path and message, falling back to the SDK's
// message.
func runFlowsValidation(h *hookContext, s *subject) int {
	errDoc, _ := flowsErrorDoc(s.api.doc)
	details, _ := errDoc["detail"].([]interface{})

	var messageFields []field
	if m, ok := errDoc["message"]; ok {
		messageFields = []field{{name: "message", value: output.PyStr(m)}}
	}
	if len(details) > 1 || messageFields == nil {
		if lines, ok := locMessages(details); ok {
			messageFields = []field{
				{name: "message", value: fmt.Sprintf("%d validation errors", len(details)), multiline: true},
				{name: "errors", value: strings.Join(lines, "\n"), multiline: true},
			}
		}
	}
	if messageFields == nil {
		messageFields = []field{{name: "message", value: pyOptional(s.api.message())}}
	}
	fields := []field{
		{name: "HTTP status", value: s.api.statusText()},
		{name: "code", value: pyOptional(s.api.code)},
	}
	h.writeErrorInfo("Flows API Error", append(fields, messageFields...))
	return statusError
}

// locMessages returns "PATH: msg" for each pydantic error detail, and false
// if one lacks its loc or msg.
func locMessages(details []interface{}) ([]string, bool) {
	lines := make([]string, 0, len(details))
	for _, d := range details {
		doc, ok := d.(map[string]interface{})
		if !ok {
			return nil, false
		}
		loc, okLoc := doc["loc"]
		msg, okMsg := doc["msg"]
		if !okLoc || !okMsg {
			return nil, false
		}
		lines = append(lines, jsonPathFromLoc(loc)+": "+output.PyStr(msg))
	}
	return lines, true
}

// matchFlowsError matches a Flows error with an $.error.detail (without
// one, the Python hook fails, and the catch-all hook handles it here).
func matchFlowsError(_ *hookContext, s *subject) bool {
	if s.api == nil || s.api.class != classFlows {
		return false
	}
	errDoc, ok := flowsErrorDoc(s.api.doc)
	if !ok || errDoc == nil {
		return false
	}
	_, ok = errDoc["detail"]
	return ok
}

// runFlowsError is flows_error_hook: the error's code and $.error.message,
// and its $.error.detail: a string (wrapped at 80 columns past 120
// characters), pydantic errors as their JSON paths and messages, or other
// entries as compact JSON.
func runFlowsError(h *hookContext, s *subject) int {
	errDoc, _ := flowsErrorDoc(s.api.doc)
	var detailFields []field
	switch details := errDoc["detail"].(type) {
	case string:
		if len([]rune(details)) > 120 {
			details = fillText(details, 80)
		}
		detailFields = []field{{name: "detail", value: details, multiline: true}}
	case []interface{}:
		if lines, ok := typedLocMessages(details); ok {
			if len(lines) == 1 {
				detailFields = []field{{name: "detail", value: lines[0]}}
			} else {
				detailFields = []field{
					{name: "detail", value: fmt.Sprintf("%d errors", len(details))},
					{name: "errors", value: strings.Join(lines, "\n"), multiline: true},
				}
			}
		} else {
			lines := make([]string, len(details))
			for i, d := range details {
				lines[i] = prettyJSON(d, true)
			}
			detailFields = []field{{name: "detail", value: strings.Join(lines, "\n"), multiline: true}}
		}
	}

	fields := []field{
		{name: "HTTP status", value: s.api.statusText()},
		{name: "code", value: pyOptional(s.api.code)},
	}
	if m, ok := errDoc["message"]; ok {
		fields = append(fields, field{name: "message", value: output.PyStr(m)})
	}
	h.writeErrorInfo("Flows API Error", append(fields, detailFields...))
	return statusError
}

// typedLocMessages returns "[TYPE ]PATH: msg" for each detail when every
// one is an object with a loc and a msg, and false otherwise.
func typedLocMessages(details []interface{}) ([]string, bool) {
	lines := make([]string, 0, len(details))
	for _, d := range details {
		doc, ok := d.(map[string]interface{})
		if !ok {
			return nil, false
		}
		loc, okLoc := doc["loc"]
		msg, okMsg := doc["msg"]
		if !okLoc || !okMsg {
			return nil, false
		}
		line := jsonPathFromLoc(loc) + ": " + output.PyStr(msg)
		if t, ok := doc["type"]; ok {
			line = output.PyStr(t) + " " + line
		}
		lines = append(lines, line)
	}
	return lines, true
}

// jsonPathSpecial are the characters that make _jsonpath_from_pydantic_loc
// quote a path part.
const jsonPathSpecial = "[]'\"\\."

// jsonPathFromLoc is _jsonpath_from_pydantic_loc: a pydantic error's loc as
// a JSON Path. Integers are indices, other parts dotted names, quoted in
// brackets (with ' and \ escaped) if they contain special characters. As in
// Python, a string loc is read as its characters.
func jsonPathFromLoc(loc interface{}) string {
	var parts []interface{}
	switch l := loc.(type) {
	case []interface{}:
		parts = l
	case string:
		for _, r := range l {
			parts = append(parts, string(r))
		}
	}
	path := "$"
	for _, part := range parts {
		switch p := part.(type) {
		case float64:
			if p == math.Trunc(p) && !math.IsInf(p, 0) {
				path += "[" + strconv.FormatFloat(p, 'f', -1, 64) + "]"
			} else {
				path += "[" + output.PyStr(p) + "]"
			}
		case bool:
			path += "[" + output.PyStr(p) + "]"
		case string:
			if strings.ContainsAny(p, jsonPathSpecial) {
				escaped := strings.NewReplacer(`'`, `\'`, `\`, `\\`).Replace(p)
				path += "['" + escaped + "']"
			} else {
				path += "." + p
			}
		default:
			path += "." + output.PyStr(p)
		}
	}
	return path
}

// prettyJSON is the Python CLI's pretty_json: json.dumps with sorted keys,
// indented, or compact (separators "," and ":").
func prettyJSON(v interface{}, compact bool) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	data, err := output.DumpPython(raw, output.PyDumpOptions{Indent: !compact, SortKeys: true, Compact: compact})
	if err != nil {
		return string(raw)
	}
	return string(data)
}

// fillText is Python's textwrap.fill(text, width) with TextWrapper's
// defaults: tabs expanded, whitespace made spaces, the text split into
// words (and hyphenated words after their hyphens), lines filled greedily,
// whitespace at line breaks dropped, and words longer than a line broken.
func fillText(text string, width int) string {
	text = expandTabs(text, 8)
	text = strings.Map(func(r rune) rune {
		if isWrapSpace(r) {
			return ' '
		}
		return r
	}, text)
	chunks := wrapChunks(splitWrapChunks([]rune(text)), width)
	return strings.Join(chunks, "\n")
}

// expandTabs is str.expandtabs(tabsize).
func expandTabs(s string, tabsize int) string {
	var b strings.Builder
	col := 0
	for _, r := range s {
		switch r {
		case '\t':
			n := tabsize - col%tabsize
			b.WriteString(strings.Repeat(" ", n))
			col += n
		case '\n', '\r':
			b.WriteRune(r)
			col = 0
		default:
			b.WriteRune(r)
			col++
		}
	}
	return b.String()
}

// isWrapSpace reports whether r is in textwrap's _whitespace.
func isWrapSpace(r rune) bool { return strings.ContainsRune("\t\n\x0b\x0c\r ", r) }

// isWordChar is \w in a Python str pattern.
func isWordChar(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

// isLetter is textwrap's letter class, [^\d\W].
func isLetter(r rune) bool { return isWordChar(r) && !unicode.IsDigit(r) }

// isWordPunct is textwrap's word_punct class, [\w!"'&.,?].
func isWordPunct(r rune) bool { return isWordChar(r) || strings.ContainsRune(`!"'&.,?`, r) }

// splitWrapChunks splits text into the chunks of TextWrapper.wordsep_re:
// runs of whitespace, em-dashes between words, and words, a hyphenated
// word ending after each hyphen that has two letters (or letter, hyphen,
// letter) before it and a letter (and an optional hyphen) and a letter
// after it.
func splitWrapChunks(text []rune) [][]rune {
	at := func(i int) rune {
		if i < 0 || i >= len(text) {
			return -1
		}
		return text[i]
	}
	// emDashAt reports whether text[i:] is two or more hyphens and then a
	// word character, after a word_punct character.
	emDashAt := func(i int) (int, bool) {
		if !isWordPunct(at(i - 1)) {
			return 0, false
		}
		j := i
		for at(j) == '-' {
			j++
		}
		if j-i < 2 || !isWordChar(at(j)) {
			return 0, false
		}
		return j, true
	}
	// hyphenBreak reports whether a hyphen at i ends a hyphenated word chunk.
	hyphenBreak := func(i int) bool {
		before := (isLetter(at(i-2)) && isLetter(at(i-1))) ||
			(isLetter(at(i-3)) && at(i-2) == '-' && isLetter(at(i-1)))
		if !before || !isLetter(at(i+1)) {
			return false
		}
		return isLetter(at(i+2)) || (at(i+2) == '-' && isLetter(at(i+3)))
	}

	var chunks [][]rune
	for i := 0; i < len(text); {
		start := i
		switch {
		case isWrapSpace(text[i]):
			for i < len(text) && isWrapSpace(text[i]) {
				i++
			}
		default:
			if end, ok := emDashAt(i); ok {
				i = end
				break
			}
			// A word: the shortest run of non-whitespace that ends before
			// whitespace or the end, after a breaking hyphen, or before an
			// em-dash.
			for i++; ; i++ {
				if i >= len(text) || isWrapSpace(text[i]) {
					break
				}
				if i-1 > start && text[i-1] == '-' && hyphenBreak(i-1) {
					break
				}
				if _, ok := emDashAt(i); ok {
					break
				}
			}
		}
		chunks = append(chunks, text[start:i])
	}
	return chunks
}

// wrapChunks is TextWrapper._wrap_chunks with drop_whitespace and
// break_long_words (and break_on_hyphens) set, as by default.
func wrapChunks(chunks [][]rune, width int) []string {
	isSpace := func(c []rune) bool { return strings.TrimSpace(string(c)) == "" }
	var lines []string
	for len(chunks) > 0 {
		var line [][]rune
		lineLen := 0
		if isSpace(chunks[0]) && len(lines) > 0 {
			chunks = chunks[1:]
		}
		for len(chunks) > 0 && lineLen+len(chunks[0]) <= width {
			line = append(line, chunks[0])
			lineLen += len(chunks[0])
			chunks = chunks[1:]
		}
		if len(chunks) > 0 && len(chunks[0]) > width {
			// _handle_long_word: break the word to fill the line, after its
			// last hyphen that fits if it has one.
			spaceLeft := width - lineLen
			if width < 1 {
				spaceLeft = 1
			}
			chunk, end := chunks[0], spaceLeft
			if len(chunk) > spaceLeft {
				if hyphen := lastIndexRune(chunk[:spaceLeft], '-'); hyphen > 0 && strings.Trim(string(chunk[:hyphen]), "-") != "" {
					end = hyphen + 1
				}
			}
			line = append(line, chunk[:end])
			lineLen += end
			chunks[0] = chunk[end:]
		}
		if len(line) > 0 && isSpace(line[len(line)-1]) {
			line = line[:len(line)-1]
		}
		if len(line) > 0 {
			var b strings.Builder
			for _, c := range line {
				b.WriteString(string(c))
			}
			lines = append(lines, b.String())
		}
	}
	return lines
}

// lastIndexRune returns the index of the last r in s, or -1.
func lastIndexRune(s []rune, r rune) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == r {
			return i
		}
	}
	return -1
}
