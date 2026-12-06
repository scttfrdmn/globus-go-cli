// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"encoding/json"
	"testing"
)

// pyStruct has its fields out of key order, to check that struct fields are
// sorted by JSON key rather than written in declaration order.
type pyStruct struct {
	Zeta   string   `json:"zeta"`
	Alpha  int      `json:"alpha"`
	Nested pyNested `json:"nested"`
	List   []string `json:"list"`
	Omit   string   `json:"omit,omitempty"`
}

type pyNested struct {
	B bool        `json:"b"`
	A interface{} `json:"a"`
}

// TestMarshalPython checks MarshalPython against golden values produced by
// Python 3 with json.dumps(v, sort_keys=True) (compact) and
// json.dumps(v, indent=2, sort_keys=True) (indented), where v is the Python
// equivalent of the Go input (json.loads of it, for raw JSON).
func TestMarshalPython(t *testing.T) {
	cases := []struct {
		name            string
		in              interface{}
		compact, indent string
	}{
		{
			"nested maps and lists",
			json.RawMessage(`{"b": [1, {"d": null, "c": true}, []], "a": {"z": [], "y": {}, "x": false}}`),
			"{\"a\": {\"x\": false, \"y\": {}, \"z\": []}, \"b\": [1, {\"c\": true, \"d\": null}, []]}",
			"{\n  \"a\": {\n    \"x\": false,\n    \"y\": {},\n    \"z\": []\n  },\n  \"b\": [\n    1,\n    {\n      \"c\": true,\n      \"d\": null\n    },\n    []\n  ]\n}",
		},
		{
			"struct fields sorted by key",
			pyStruct{Zeta: "z", Alpha: 1, Nested: pyNested{B: true}, List: []string{"y", "x"}},
			"{\"alpha\": 1, \"list\": [\"y\", \"x\"], \"nested\": {\"a\": null, \"b\": true}, \"zeta\": \"z\"}",
			"{\n  \"alpha\": 1,\n  \"list\": [\n    \"y\",\n    \"x\"\n  ],\n  \"nested\": {\n    \"a\": null,\n    \"b\": true\n  },\n  \"zeta\": \"z\"\n}",
		},
		{
			"no HTML escaping",
			map[string]string{"html": "a & b <c> d", "<k&>": "</script>"},
			"{\"<k&>\": \"</script>\", \"html\": \"a & b <c> d\"}",
			"{\n  \"<k&>\": \"</script>\",\n  \"html\": \"a & b <c> d\"\n}",
		},
		{
			"non-ASCII escaped, astral as a surrogate pair",
			map[string]string{"text": "café ñ 日本 \U0001F600"},
			"{\"text\": \"caf\\u00e9 \\u00f1 \\u65e5\\u672c \\ud83d\\ude00\"}",
			"{\n  \"text\": \"caf\\u00e9 \\u00f1 \\u65e5\\u672c \\ud83d\\ude00\"\n}",
		},
		{
			"control characters",
			map[string]string{"ctl": "\x00\x01\x1f\x7f\b\f\n\r\t\"\\/ \u2028 \u0085"},
			"{\"ctl\": \"\\u0000\\u0001\\u001f\\u007f\\b\\f\\n\\r\\t\\\"\\\\/ \\u2028 \\u0085\"}",
			"{\n  \"ctl\": \"\\u0000\\u0001\\u001f\\u007f\\b\\f\\n\\r\\t\\\"\\\\/ \\u2028 \\u0085\"\n}",
		},
		{
			"keys sorted by code point",
			map[string]int{"é": 1, "z": 2, "A": 3, "\U0001F600": 4, "\uffff": 5},
			"{\"A\": 3, \"z\": 2, \"\\u00e9\": 1, \"\\uffff\": 5, \"\\ud83d\\ude00\": 4}",
			"{\n  \"A\": 3,\n  \"z\": 2,\n  \"\\u00e9\": 1,\n  \"\\uffff\": 5,\n  \"\\ud83d\\ude00\": 4\n}",
		},
		{
			"integers exact and floats in Python repr",
			json.RawMessage(`[0, -0, 12345678901234567890, -98765432109876543210, 1.0, 1e20, 0.1, -0.0, 1.50, 1E+2, 1.5e-7, 1e16, 1e15, 0.0001, 0.00001, 1e400, -1e400]`),
			"[0, 0, 12345678901234567890, -98765432109876543210, 1.0, 1e+20, 0.1, -0.0, 1.5, 100.0, 1.5e-07, 1e+16, 1000000000000000.0, 0.0001, 1e-05, Infinity, -Infinity]",
			"[\n  0,\n  0,\n  12345678901234567890,\n  -98765432109876543210,\n  1.0,\n  1e+20,\n  0.1,\n  -0.0,\n  1.5,\n  100.0,\n  1.5e-07,\n  1e+16,\n  1000000000000000.0,\n  0.0001,\n  1e-05,\n  Infinity,\n  -Infinity\n]",
		},
		{
			// encoding/json writes these Go float64 values with a fraction or
			// an exponent, so they stay floats.
			"Go floats",
			map[string]float64{"frac": 0.25, "tiny": 1e-07, "huge": 1e21},
			"{\"frac\": 0.25, \"huge\": 1e+21, \"tiny\": 1e-07}",
			"{\n  \"frac\": 0.25,\n  \"huge\": 1e+21,\n  \"tiny\": 1e-07\n}",
		},
		{
			"null, booleans and empty containers",
			[]interface{}{nil, true, false, "", []string{}, map[string]int{}},
			"[null, true, false, \"\", [], {}]",
			"[\n  null,\n  true,\n  false,\n  \"\",\n  [],\n  {}\n]",
		},
		{"empty list", []int{}, "[]", "[]"},
		{"empty object", struct{}{}, "{}", "{}"},
		{"null", nil, "null", "null"},
		{"string", "x", "\"x\"", "\"x\""},
		{"json.Number", json.Number("2.50"), "2.5", "2.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, form := range []struct {
				indent bool
				want   string
			}{{false, tc.compact}, {true, tc.indent}} {
				got, err := MarshalPython(tc.in, form.indent)
				if err != nil {
					t.Fatalf("MarshalPython(indent=%v): %v", form.indent, err)
				}
				if string(got) != form.want {
					t.Errorf("MarshalPython(indent=%v):\n%s\nwant:\n%s", form.indent, got, form.want)
				}
			}
		})
	}
}

func TestMarshalPythonError(t *testing.T) {
	if _, err := MarshalPython(func() {}, true); err == nil {
		t.Error("MarshalPython(func) succeeded, want an error")
	}
	if _, err := MarshalPython(json.RawMessage(`{`), false); err == nil {
		t.Error("MarshalPython(invalid JSON) succeeded, want an error")
	}
}

// TestMarshalPythonOrdered checks MarshalPythonOrdered against golden values
// produced by Python 3 with data = json.loads(in), then json.dumps(data)
// (compact) and json.dumps(data, indent=2) (indented), which equals
// json.dumps(data, indent=2, separators=(",", ": ")).
func TestMarshalPythonOrdered(t *testing.T) {
	cases := []struct {
		name, in        string
		compact, indent string
	}{
		{
			"key order kept at every level",
			`{"b": [1, {"d": null, "c": true}, []], "a": {"z": [], "y": {}, "x": false}}`,
			"{\"b\": [1, {\"d\": null, \"c\": true}, []], \"a\": {\"z\": [], \"y\": {}, \"x\": false}}",
			"{\n  \"b\": [\n    1,\n    {\n      \"d\": null,\n      \"c\": true\n    },\n    []\n  ],\n  \"a\": {\n    \"z\": [],\n    \"y\": {},\n    \"x\": false\n  }\n}",
		},
		{
			"repeated key keeps its first position and last value",
			`{"b": 1, "a": 2, "b": 3, "c": {"y": 1, "x": 2, "y": [3]}}`,
			"{\"b\": 3, \"a\": 2, \"c\": {\"y\": [3], \"x\": 2}}",
			"{\n  \"b\": 3,\n  \"a\": 2,\n  \"c\": {\n    \"y\": [\n      3\n    ],\n    \"x\": 2\n  }\n}",
		},
		{
			// globus-sdk 4.10.0 testing data, flows get_run_definition.
			"run definition fixture",
			`{"flow_id": "24bc4997-b483-4c25-a19c-64b0afc00743", "definition": {"States": {"no-op": {"End": true, "Type": "Pass"}}, "StartAt": "no-op"}, "input_schema": {}}`,
			"{\"flow_id\": \"24bc4997-b483-4c25-a19c-64b0afc00743\", \"definition\": {\"States\": {\"no-op\": {\"End\": true, \"Type\": \"Pass\"}}, \"StartAt\": \"no-op\"}, \"input_schema\": {}}",
			"{\n  \"flow_id\": \"24bc4997-b483-4c25-a19c-64b0afc00743\",\n  \"definition\": {\n    \"States\": {\n      \"no-op\": {\n        \"End\": true,\n        \"Type\": \"Pass\"\n      }\n    },\n    \"StartAt\": \"no-op\"\n  },\n  \"input_schema\": {}\n}",
		},
		{
			"strings escaped as with ensure_ascii",
			"{\"z\": \"café <&> \u2028 😀\", \"a\": \"\\u0000\\t\\\"\\\\/\"}",
			"{\"z\": \"caf\\u00e9 <&> \\u2028 \\ud83d\\ude00\", \"a\": \"\\u0000\\t\\\"\\\\/\"}",
			"{\n  \"z\": \"caf\\u00e9 <&> \\u2028 \\ud83d\\ude00\",\n  \"a\": \"\\u0000\\t\\\"\\\\/\"\n}",
		},
		{
			"numbers as Python prints them",
			`[0, -0, 12345678901234567890, 1.0, 1e20, 1.50, 1E+2, 1e400, -1e400, 0.00001]`,
			"[0, 0, 12345678901234567890, 1.0, 1e+20, 1.5, 100.0, Infinity, -Infinity, 1e-05]",
			"[\n  0,\n  0,\n  12345678901234567890,\n  1.0,\n  1e+20,\n  1.5,\n  100.0,\n  Infinity,\n  -Infinity,\n  1e-05\n]",
		},
		{
			"input whitespace ignored",
			`  {"a" : 1 ,"B":[ ] }  `,
			"{\"a\": 1, \"B\": []}",
			"{\n  \"a\": 1,\n  \"B\": []\n}",
		},
		{"null", `null`, "null", "null"},
		{"string", `"x"`, "\"x\"", "\"x\""},
		{"bool", `true`, "true", "true"},
		{"empty list", `[]`, "[]", "[]"},
		{"empty object", `{}`, "{}", "{}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, form := range []struct {
				indent bool
				want   string
			}{{false, tc.compact}, {true, tc.indent}} {
				got, err := MarshalPythonOrdered(json.RawMessage(tc.in), form.indent)
				if err != nil {
					t.Fatalf("MarshalPythonOrdered(indent=%v): %v", form.indent, err)
				}
				if string(got) != form.want {
					t.Errorf("MarshalPythonOrdered(indent=%v):\n%s\nwant:\n%s", form.indent, got, form.want)
				}
			}
		})
	}
}

func TestMarshalPythonOrderedError(t *testing.T) {
	for _, in := range []string{``, `{`, `[1,`, `{"a" 1}`, `{"a": 1}}`, `{} {}`, `]`, `{1: 2}`} {
		if got, err := MarshalPythonOrdered(json.RawMessage(in), true); err == nil {
			t.Errorf("MarshalPythonOrdered(%q) = %q, want an error", in, got)
		}
	}
}

// TestFormatJSONMatchesPython checks the -F json printer: the indented form
// and a trailing newline, as click.echo(json.dumps(data, indent=2,
// sort_keys=True)) prints.
func TestFormatJSONMatchesPython(t *testing.T) {
	var buf bytes.Buffer
	data := map[string]interface{}{"name": "Ünïcode & <html>", "count": 3, "tags": []string{}}
	if err := NewFormatter("json", &buf).FormatOutput(data, nil); err != nil {
		t.Fatal(err)
	}
	const want = "{\n  \"count\": 3,\n  \"name\": \"\\u00dcn\\u00efcode & <html>\",\n  \"tags\": []\n}\n"
	if buf.String() != want {
		t.Errorf("output:\n%q\nwant:\n%q", buf.String(), want)
	}
}

// TestPyNumber checks number literals against Python's str(json.loads(n)),
// which the unix and text printers show.
func TestPyNumber(t *testing.T) {
	cases := map[string]string{
		"1.50": "1.5", "2.0": "2.0", "1e400": "inf", "-1e400": "-inf",
		"12345678901234567890": "12345678901234567890", "-0": "0", "7": "7",
	}
	for in, want := range cases {
		if got := pyNumber(json.Number(in)); got != want {
			t.Errorf("pyNumber(%s) = %q, want %q", in, got, want)
		}
	}
}

// TestPyFloatRepr checks floats against Python's repr(float), which
// json.dumps uses.
func TestPyFloatRepr(t *testing.T) {
	tenth, fifth := 0.1, 0.2
	cases := map[float64]string{
		0: "0.0", 1.5: "1.5", 2: "2.0", -0.25: "-0.25", 100: "100.0",
		1234567: "1234567.0", 1e15: "1000000000000000.0", 1e16: "1e+16",
		123456789012345678: "1.2345678901234568e+17", 0.0001: "0.0001",
		0.00001: "1e-05", 1.5e-7: "1.5e-07", 1e100: "1e+100", -2.5e300: "-2.5e+300",
		tenth + fifth: "0.30000000000000004",
	}
	for f, want := range cases {
		if got := pyFloatRepr(f); got != want {
			t.Errorf("pyFloatRepr(%v) = %q, want %q", f, got, want)
		}
	}
}
