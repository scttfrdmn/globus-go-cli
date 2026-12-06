// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// MarshalPython encodes v as Python globus-cli prints JSON: the document v
// marshals to, written by Python's json.dumps with sort_keys=True. With
// indent it matches the -F json printer, json.dumps(data, indent=2,
// sort_keys=True); without, it matches the compact json.dumps(data,
// sort_keys=True) of the SortedJson formatter, with ", " and ": " separators.
//
// Object keys are sorted. Strings are ASCII-only (ensure_ascii): characters
// outside printable ASCII are written as \uXXXX escapes, with a UTF-16
// surrogate pair above the BMP, and &, < and > are not escaped. Numbers are
// printed as Python prints the value json.loads gives for them: integers
// exactly, however large, and floats in Python's repr form (1.50 is 1.5, 1e20
// is 1e+20, an overflow is Infinity). Because v is first marshaled with
// encoding/json, a whole Go float64 such as 2.0 is written as an integer.
// There is no trailing newline.
func MarshalPython(v interface{}, indent bool) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc interface{}
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	e := pyEncoder{indent: indent}
	if err := e.value(doc, 0); err != nil {
		return nil, err
	}
	return e.buf.Bytes(), nil
}

// MarshalPythonOrdered encodes the JSON document raw as Python's json.dumps
// writes json.loads(raw) without sort_keys: as MarshalPython does, except that
// object members keep the order they have in raw, as a Python dict keeps the
// order they were loaded in. A key repeated within one object keeps its first
// position and takes its last value, as json.loads does. With indent it
// matches json.dumps(data, indent=2), the separators=(",", ": ") form;
// without, the compact json.dumps(data). This is the printer for commands
// that pass sort_json_keys=False, and for the text output of commands that
// call json.dumps on a response document themselves. There is no trailing
// newline.
func MarshalPythonOrdered(raw json.RawMessage, indent bool) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	doc, err := decodeOrdered(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON: data after the top-level value")
	}
	e := pyEncoder{indent: indent}
	if err := e.value(doc, 0); err != nil {
		return nil, err
	}
	return e.buf.Bytes(), nil
}

// pyObject is a JSON object with its member keys in document order.
type pyObject struct {
	keys   []string
	values map[string]interface{}
}

// decodeOrdered reads the next JSON value from dec, decoding objects as
// *pyObject so their key order is kept. Numbers are json.Number (dec has
// UseNumber set).
func decodeOrdered(dec *json.Decoder) (interface{}, error) {
	tok, err := dec.Token()
	if err == io.EOF {
		return nil, io.ErrUnexpectedEOF
	}
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		// A string, json.Number, bool or nil.
		return tok, nil
	}
	switch delim {
	case '{':
		obj := &pyObject{values: map[string]interface{}{}}
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyTok.(string)
			if !ok {
				return nil, fmt.Errorf("invalid JSON: object key %v is not a string", keyTok)
			}
			val, err := decodeOrdered(dec)
			if err != nil {
				return nil, err
			}
			if _, seen := obj.values[key]; !seen {
				obj.keys = append(obj.keys, key)
			}
			obj.values[key] = val
		}
		return obj, closeDelim(dec)
	case '[':
		list := []interface{}{}
		for dec.More() {
			val, err := decodeOrdered(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, val)
		}
		return list, closeDelim(dec)
	default:
		return nil, fmt.Errorf("invalid JSON: unexpected %v", delim)
	}
}

// closeDelim consumes the "}" or "]" that ends the object or array dec is in.
func closeDelim(dec *json.Decoder) error {
	_, err := dec.Token()
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// pyEncoder writes a decoded JSON document the way Python's json.dumps does.
type pyEncoder struct {
	buf    bytes.Buffer
	indent bool
}

// value writes v, a value decoded with UseNumber, at nesting depth.
func (e *pyEncoder) value(v interface{}, depth int) error {
	switch v := v.(type) {
	case nil:
		e.buf.WriteString("null")
	case bool:
		e.buf.WriteString(strconv.FormatBool(v))
	case json.Number:
		e.buf.WriteString(pyJSONNumber(v))
	case string:
		writePyString(&e.buf, v)
	case []interface{}:
		if len(v) == 0 {
			e.buf.WriteString("[]")
			return nil
		}
		e.buf.WriteByte('[')
		for i, item := range v {
			e.separator(i, depth+1)
			if err := e.value(item, depth+1); err != nil {
				return err
			}
		}
		e.newline(depth)
		e.buf.WriteByte(']')
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		// Byte order of UTF-8 is code point order, as Python sorts str keys.
		sort.Strings(keys)
		return e.object(keys, v, depth)
	case *pyObject:
		return e.object(v.keys, v.values, depth)
	default:
		return fmt.Errorf("unexpected JSON value of type %T", v)
	}
	return nil
}

// object writes an object at nesting depth with its members in keys order.
func (e *pyEncoder) object(keys []string, values map[string]interface{}, depth int) error {
	if len(keys) == 0 {
		e.buf.WriteString("{}")
		return nil
	}
	e.buf.WriteByte('{')
	for i, k := range keys {
		e.separator(i, depth+1)
		writePyString(&e.buf, k)
		e.buf.WriteString(": ")
		if err := e.value(values[k], depth+1); err != nil {
			return err
		}
	}
	e.newline(depth)
	e.buf.WriteByte('}')
	return nil
}

// separator writes what precedes the i'th member of a container whose
// members are at depth: "," and a newline indent when indenting, otherwise
// ", " between members.
func (e *pyEncoder) separator(i, depth int) {
	if i > 0 {
		e.buf.WriteByte(',')
		if !e.indent {
			e.buf.WriteByte(' ')
		}
	}
	e.newline(depth)
}

// newline starts a new line indented two spaces per depth, when indenting.
func (e *pyEncoder) newline(depth int) {
	if e.indent {
		e.buf.WriteByte('\n')
		e.buf.WriteString(strings.Repeat("  ", depth))
	}
}

// writePyString writes s quoted as json.dumps does with ensure_ascii=True.
func writePyString(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	writeU := func(r rune) {
		b.WriteString(`\u`)
		b.WriteByte(hex[r>>12&0xf])
		b.WriteByte(hex[r>>8&0xf])
		b.WriteByte(hex[r>>4&0xf])
		b.WriteByte(hex[r&0xf])
	}
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case r >= ' ' && r <= '~':
				b.WriteByte(byte(r))
			case r > 0xffff:
				r1, r2 := utf16.EncodeRune(r)
				writeU(r1)
				writeU(r2)
			default:
				writeU(r)
			}
		}
	}
	b.WriteByte('"')
}

// pyJSONNumber renders the number literal n as json.dumps(json.loads(n))
// does: like pyNumber, except that an overflowing float is Infinity.
func pyJSONNumber(n json.Number) string {
	switch s := pyNumber(n); s {
	case "inf":
		return "Infinity"
	case "-inf":
		return "-Infinity"
	default:
		return s
	}
}

// pyNumber returns Python's repr of the value json.loads gives for the number
// literal n: an int, written exactly, for a literal with no fraction or
// exponent, and otherwise a float in repr form ("inf" if it overflows).
func pyNumber(n json.Number) string {
	s := string(n)
	if !strings.ContainsAny(s, ".eE") {
		if s == "-0" {
			return "0"
		}
		return s
	}
	f, err := strconv.ParseFloat(s, 64)
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	case err != nil:
		return s
	}
	return pyFloatRepr(f)
}

// pyFloatRepr formats a finite f as Python's repr(float) does: the shortest
// digits that round-trip, in fixed notation with at least one fractional
// digit, or in exponent notation (two-digit exponent) when the decimal
// exponent is below -4 or above 15.
func pyFloatRepr(f float64) string {
	// "-d.ddde±XX": split into sign, digits and the decimal point position.
	s := strconv.FormatFloat(f, 'e', -1, 64)
	sign := ""
	if s[0] == '-' {
		sign, s = "-", s[1:]
	}
	mantissa, expStr, _ := strings.Cut(s, "e")
	exp, _ := strconv.Atoi(expStr)
	digits := strings.Replace(mantissa, ".", "", 1)
	point := exp + 1 // digits before the decimal point

	if point <= -4 || point > 16 {
		m := digits[:1]
		if len(digits) > 1 {
			m += "." + digits[1:]
		}
		esign := "+"
		if exp < 0 {
			esign, exp = "-", -exp
		}
		return fmt.Sprintf("%s%se%s%02d", sign, m, esign, exp)
	}
	switch {
	case point <= 0:
		return sign + "0." + strings.Repeat("0", -point) + digits
	case point >= len(digits):
		return sign + digits + strings.Repeat("0", point-len(digits)) + ".0"
	default:
		return sign + digits[:point] + "." + digits[point:]
	}
}
