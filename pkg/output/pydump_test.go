// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"encoding/json"
	"testing"
)

func TestDumpPython(t *testing.T) {
	const doc = `{"b": 1, "a": [1, 2.50, "é"], "c": {}, "d": {"y": 1, "x": null}, "b": 2}`
	for _, tc := range []struct {
		name string
		opts PyDumpOptions
		want string
	}{
		// json.dumps(json.loads(doc), indent=2): key order kept; a repeated
		// key keeps its first position and its last value.
		{"indent", PyDumpOptions{Indent: true},
			"{\n  \"b\": 2,\n  \"a\": [\n    1,\n    2.5,\n    \"\\u00e9\"\n  ],\n  \"c\": {},\n  \"d\": {\n    \"y\": 1,\n    \"x\": null\n  }\n}"},
		{"one line", PyDumpOptions{}, `{"b": 2, "a": [1, 2.5, "\u00e9"], "c": {}, "d": {"y": 1, "x": null}}`},
		{"compact sorted", PyDumpOptions{SortKeys: true, Compact: true}, `{"a":[1,2.5,"\u00e9"],"b":2,"c":{},"d":{"x":null,"y":1}}`},
	} {
		got, err := DumpPython([]byte(doc), tc.opts)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s (%v)\nwant %s", tc.name, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "{", `{"a": 1} 2`, "nope"} {
		if _, err := DumpPython([]byte(bad), PyDumpOptions{}); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

func TestPyStr(t *testing.T) {
	var doc interface{}
	if err := json.Unmarshal([]byte(`{"a": [1, "x'y", 2.5, true], "b": null, "c": "it's \"q\"\n\u0001"}`), &doc); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		v    interface{}
		want string
	}{
		{"plain", "plain"},
		{nil, "None"},
		{false, "False"},
		{float64(3), "3"},
		{1.5e-7, "1.5e-07"},
		{doc, `{'a': [1, "x'y", 2.5, True], 'b': None, 'c': 'it\'s "q"\n\x01'}`},
	} {
		if got := PyStr(tc.v); got != tc.want {
			t.Errorf("PyStr(%#v) = %s, want %s", tc.v, got, tc.want)
		}
	}
}
