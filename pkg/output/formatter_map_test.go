// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// genericResponse mirrors the SDK's map-backed response types.
type genericResponse map[string]interface{}

func decodeJSON(t *testing.T, s string) interface{} {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func renderAs(t *testing.T, format FormatType, data interface{}, headers []string) string {
	t.Helper()
	t.Setenv(FoldTablesEnvVar, "false")
	var buf bytes.Buffer
	f := &Formatter{Format: format, Writer: &buf}
	if err := f.FormatOutput(data, headers); err != nil {
		t.Fatalf("%s: %v", format, err)
	}
	return buf.String()
}

func TestMapRecordWithoutHeaders(t *testing.T) {
	data := genericResponse{
		"task_id":     "abc",
		"is_paused":   true,
		"pause_rules": []interface{}{map[string]interface{}{"id": "r1", "modify": false}},
		"count":       float64(3),
	}

	text := renderAs(t, FormatText, data, nil)
	want := "count:       3\n" +
		"is_paused:   true\n" +
		"pause_rules: [{id: r1, modify: false}]\n" +
		"task_id:     abc\n"
	if text != want {
		t.Errorf("text record:\n%q\nwant\n%q", text, want)
	}

	unix := renderAs(t, FormatUnix, &data, nil)
	if want := "count\t3\nis_paused\ttrue\npause_rules\t[{id: r1, modify: false}]\ntask_id\tabc\n"; unix != want {
		t.Errorf("unix record:\n%q\nwant\n%q", unix, want)
	}

	rows, err := csv.NewReader(strings.NewReader(renderAs(t, FormatCSV, data, nil))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || strings.Join(rows[0], ",") != "count,is_paused,pause_rules,task_id" || rows[1][3] != "abc" {
		t.Errorf("csv record: %q", rows)
	}
}

func TestMapWithHeadersIsOneRow(t *testing.T) {
	data := map[string]interface{}{"display_name": "Data", "id": "c1", "extra": "x"}
	headers := []string{"ID", "DisplayName"}

	text := renderAs(t, FormatText, data, headers)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[2], "c1") || !strings.Contains(lines[2], "Data") {
		t.Errorf("text row: %q", text)
	}
	if got := renderAs(t, FormatUnix, data, headers); got != "c1\tData\n" {
		t.Errorf("unix row: %q", got)
	}
	if got := renderAs(t, FormatCSV, data, headers); got != "ID,DisplayName\nc1,Data\n" {
		t.Errorf("csv row: %q", got)
	}
}

func TestSliceOfMapsDerivesColumns(t *testing.T) {
	data := decodeJSON(t, `[{"code":"STARTED","time":"t1"},{"code":"SUCCEEDED","is_error":false,"time":"t2"}]`)

	if got, want := renderAs(t, FormatUnix, data, nil), "STARTED\t\tt1\nSUCCEEDED\tfalse\tt2\n"; got != want {
		t.Errorf("unix rows: %q, want %q", got, want)
	}
	if got := renderAs(t, FormatCSV, data, nil); !strings.HasPrefix(got, "code,is_error,time\n") {
		t.Errorf("csv header: %q", got)
	}
	text := renderAs(t, FormatText, data, []string{"Time", "Code", "Is Error"})
	if !strings.Contains(text, "t2") || !strings.Contains(text, "SUCCEEDED") || !strings.Contains(text, "false") {
		t.Errorf("text rows: %q", text)
	}
}

func TestMapsWithNonStringKeysAndNils(t *testing.T) {
	data := map[int]interface{}{2: nil, 1: "one"}
	if got := renderAs(t, FormatUnix, data, nil); got != "1\tone\n2\t\n" {
		t.Errorf("unix: %q", got)
	}
	var nilPtr *string
	if got := formatValue(reflect.ValueOf(nilPtr)); got != "" {
		t.Errorf("nil pointer formatted as %q", got)
	}
	s := "x"
	if got := formatValue(reflect.ValueOf(&s)); got != "x" {
		t.Errorf("pointer formatted as %q", got)
	}
}

func TestEmptyMapRecord(t *testing.T) {
	for _, format := range []FormatType{FormatText, FormatUnix} {
		if got := renderAs(t, format, map[string]interface{}{}, nil); got != "" {
			t.Errorf("%s: empty map rendered %q", format, got)
		}
	}
}
