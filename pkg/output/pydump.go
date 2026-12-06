// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
)

// PyDumpOptions are the json.dumps arguments DumpPython follows.
type PyDumpOptions struct {
	// Indent is indent=2: one member per line, indented two spaces per level.
	Indent bool
	// SortKeys is sort_keys=True. Otherwise object keys keep their order in
	// the document.
	SortKeys bool
	// Compact is separators=(",", ":"). Otherwise members are separated by
	// ", " (or "," at the end of a line when indenting) and keys by ": ".
	Compact bool
}

// DumpPython re-encodes the JSON document raw as Python prints
// json.dumps(json.loads(raw), ...) with opts: strings ASCII-only, numbers as
// Python prints them (see MarshalPython), and, unless opts.SortKeys, object
// keys in their order in raw (a repeated key keeps its first position and
// its last value, as json.loads does). There is no trailing newline.
func DumpPython(raw []byte, opts PyDumpOptions) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	doc, err := decodeOrdered(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("unexpected data after the JSON document")
	}
	d := pyDumper{opts: opts}
	d.value(doc, 0)
	return d.buf.Bytes(), nil
}

// pyDumper writes a decodeOrdered document (see pyjson.go) as json.dumps does.
type pyDumper struct {
	buf  bytes.Buffer
	opts PyDumpOptions
}

// value writes v at nesting depth.
func (d *pyDumper) value(v interface{}, depth int) {
	switch v := v.(type) {
	case nil:
		d.buf.WriteString("null")
	case bool:
		if v {
			d.buf.WriteString("true")
		} else {
			d.buf.WriteString("false")
		}
	case json.Number:
		d.buf.WriteString(pyJSONNumber(v))
	case string:
		writePyString(&d.buf, v)
	case []interface{}:
		if len(v) == 0 {
			d.buf.WriteString("[]")
			return
		}
		d.buf.WriteByte('[')
		for i, item := range v {
			d.separator(i, depth+1)
			d.value(item, depth+1)
		}
		d.newline(depth)
		d.buf.WriteByte(']')
	case *pyObject:
		if len(v.keys) == 0 {
			d.buf.WriteString("{}")
			return
		}
		keys := v.keys
		if d.opts.SortKeys {
			keys = append([]string(nil), keys...)
			// Byte order of UTF-8 is code point order, as Python sorts str keys.
			sort.Strings(keys)
		}
		d.buf.WriteByte('{')
		for i, k := range keys {
			d.separator(i, depth+1)
			writePyString(&d.buf, k)
			if d.opts.Compact {
				d.buf.WriteByte(':')
			} else {
				d.buf.WriteString(": ")
			}
			d.value(v.values[k], depth+1)
		}
		d.newline(depth)
		d.buf.WriteByte('}')
	}
}

// separator writes what precedes the i'th member of a container whose
// members are at depth.
func (d *pyDumper) separator(i, depth int) {
	if i > 0 {
		d.buf.WriteByte(',')
		if !d.opts.Indent && !d.opts.Compact {
			d.buf.WriteByte(' ')
		}
	}
	d.newline(depth)
}

// newline starts a new line indented two spaces per depth, when indenting.
func (d *pyDumper) newline(depth int) {
	if d.opts.Indent {
		d.buf.WriteByte('\n')
		d.buf.WriteString(strings.Repeat("  ", depth))
	}
}

// PyStr returns Python's str() of v, a value as encoding/json decodes it
// into an interface{}: a string is itself, null is None, booleans are True
// and False, a whole number is an integer and other numbers floats in repr
// form, and lists and objects are their Python repr (object keys sorted).
func PyStr(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return pyRepr(v)
}

// pyRepr returns Python's repr() of the json.loads value v.
func pyRepr(v interface{}) string {
	switch v := v.(type) {
	case nil:
		return "None"
	case bool:
		if v {
			return "True"
		}
		return "False"
	case float64:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return pyNumber(json.Number(raw))
	case json.Number:
		return pyNumber(v)
	case string:
		return pyStringRepr(v)
	case []interface{}:
		items := make([]string, len(v))
		for i, item := range v {
			items[i] = pyRepr(item)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]string, len(keys))
		for i, k := range keys {
			items[i] = pyStringRepr(k) + ": " + pyRepr(v[k])
		}
		return "{" + strings.Join(items, ", ") + "}"
	}
	return fmt.Sprint(v)
}

// PyRepr returns Python's repr() of the string s, as an f-string's {s!r}
// prints it (see pyStringRepr).
func PyRepr(s string) string { return pyStringRepr(s) }

// pyStringRepr returns Python's repr() of s: single-quoted, or double-quoted
// when s contains a single quote and no double quote, with backslashes, the
// quote, and unprintable characters escaped.
func pyStringRepr(s string) string {
	quote := '\''
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == quote || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r != ' ' && !unicode.IsPrint(r):
			switch {
			case r < 0x100:
				fmt.Fprintf(&b, `\x%02x`, r)
			case r < 0x10000:
				fmt.Fprintf(&b, `\u%04x`, r)
			default:
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteRune(quote)
	return b.String()
}
