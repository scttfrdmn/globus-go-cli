// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package collection

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// record is an ordered list of "Key: value" rows, like a Python CLI RECORD.
type record [][2]string

// add appends a row.
func (r *record) add(key, value string) { *r = append(*r, [2]string{key, value}) }

// addIf appends a row only when value is non-empty. It approximates the Python
// CLI's filter_fields (which drops fields absent from the document) for SDK
// fields that cannot distinguish "absent" from "empty".
func (r *record) addIf(key, value string) {
	if value != "" {
		r.add(key, value)
	}
}

// printRecord prints key/value pairs as an aligned record, like the Python
// CLI's RECORD text mode.
func printRecord(w io.Writer, fields record) {
	width := 0
	for _, f := range fields {
		if len(f[0]) > width {
			width = len(f[0])
		}
	}
	for _, f := range fields {
		fmt.Fprintf(w, "%-*s %s\n", width+1, f[0]+":", f[1])
	}
}

// formatter returns the output formatter for the command's writer.
func formatter(cmd *cobra.Command) *output.Formatter {
	return output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
}

// displayRecord renders a single service document: -F json emits doc, -F unix
// one tab-separated line of the record values, and text the aligned record.
func displayRecord(cmd *cobra.Command, doc interface{}, rec record) error {
	f := formatter(cmd)
	switch f.Format {
	case output.FormatJSON:
		return f.FormatOutput(doc, nil)
	case output.FormatUnix:
		vals := make([]string, 0, len(rec))
		for _, row := range rec {
			vals = append(vals, row[1])
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), strings.Join(vals, "\t"))
		return err
	default:
		printRecord(cmd.OutOrStdout(), rec)
		return nil
	}
}

// displayRecordList renders a list of records separated by blank lines (the
// Python CLI's RECORD_LIST text mode); -F json emits doc.
func displayRecordList(cmd *cobra.Command, doc interface{}, recs []record) error {
	f := formatter(cmd)
	switch f.Format {
	case output.FormatJSON:
		return f.FormatOutput(doc, nil)
	case output.FormatUnix:
		for _, rec := range recs {
			vals := make([]string, 0, len(rec))
			for _, row := range rec {
				vals = append(vals, row[1])
			}
			fmt.Fprintln(cmd.OutOrStdout(), strings.Join(vals, "\t"))
		}
		return nil
	default:
		for i, rec := range recs {
			if i > 0 {
				fmt.Fprintln(cmd.OutOrStdout())
			}
			printRecord(cmd.OutOrStdout(), rec)
		}
		return nil
	}
}

// displayTable renders rows (a slice of structs whose field names are the
// headers) as a table; -F json emits doc instead.
func displayTable(cmd *cobra.Command, doc interface{}, rows interface{}, headers []string) error {
	f := formatter(cmd)
	if f.Format == output.FormatJSON {
		return f.FormatOutput(doc, nil)
	}
	return f.FormatOutput(rows, headers)
}

// successResult is what -F json emits for GCS operations whose SDK method
// returns no response document (deletes): the result code GCS reports for a
// successful request.
type successResult struct {
	Code string `json:"code"`
}

// displaySuccess prints the text the Python CLI shows for a GCS operation that
// succeeded but whose response document the SDK does not return.
func displaySuccess(cmd *cobra.Command, text string) error {
	f := formatter(cmd)
	if f.Format == output.FormatJSON {
		return f.FormatOutput(successResult{Code: "success"}, nil)
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), text)
	return err
}

// pyBool renders a boolean like the Python CLI ("True"/"False"); nil (absent
// or null) renders as "None".
func pyBool(b *bool) string {
	switch {
	case b == nil:
		return "None"
	case *b:
		return "True"
	default:
		return "False"
	}
}

// pyBoolIf is pyBool for record fields the Python CLI hides when absent or
// null (filter_fields): nil renders as "", which record.addIf skips.
func pyBoolIf(b *bool) string {
	if b == nil {
		return ""
	}
	return pyBool(b)
}

// boolValue is the value of b, false when nil.
func boolValue(b *bool) bool { return b != nil && *b }

// orNone renders an empty string as "None", like the Python CLI renders null.
func orNone(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

// joinList renders a string list like the Python CLI's Array formatter
// (comma-delimited), or "None" when empty.
func joinList(vals []string) string {
	if len(vals) == 0 {
		return "None"
	}
	return strings.Join(vals, ",")
}

// sortedList is joinList over a sorted copy (the SortedArray formatter).
func sortedList(vals []string) string {
	c := append([]string(nil), vals...)
	sort.Strings(c)
	return joinList(c)
}

// itoaNonZero renders a non-zero int, or "" for zero.
func itoaNonZero(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// gcsConnectors maps GCS connector IDs to names, matching globus-sdk-python's
// ConnectorTable (the Go SDK has no connector table).
var gcsConnectors = map[string]string{
	"7251f6c8-93c9-11eb-95ba-12704e0d6a4d": "ActiveScale",
	"9436da0c-a444-11eb-af93-12704e0d6a4d": "Azure Blob",
	"7e3f3f5e-350c-4717-891a-2f451c24b0d4": "BlackPearl",
	"7c100eae-40fe-11e9-95a3-9cb6d0d9fd63": "Box",
	"1b6374b0-f6a4-4cf7-a26f-f262d9c6ca72": "Ceph",
	"49b00fd6-63f1-48ae-b27f-d8af4589f876": "Dropbox",
	"56366b96-ac98-11e9-abac-9cb6d0d9fd63": "Google Cloud Storage",
	"976cf0cf-78c3-4aab-82d2-7c16adbcc281": "Google Drive",
	"fb656a17-0f69-4e59-95ff-d0a62ca7bdf5": "HPSS",
	"e47b6920-ff57-11ea-8aaa-000c297ab3c2": "iRODS",
	"145812c8-decc-41f1-83cf-bb2a85a2a70b": "POSIX",
	"052be037-7dda-4d20-b163-3077314dc3e6": "POSIX Staging",
	"28ef55da-1f97-11eb-bdfd-12704e0d6a4d": "OneDrive",
	"7643e831-5f6c-4b47-a07f-8ee90f401d23": "S3",
}

// connectorName renders a connector ID like the Python CLI's
// ConnectorIdFormatter.
func connectorName(id string) string {
	if id == "" {
		return ""
	}
	if name, ok := gcsConnectors[strings.ToLower(id)]; ok {
		return name
	}
	return fmt.Sprintf("UNKNOWN (%s)", id)
}

// sortedJSON renders raw JSON like Python's json.dumps(value, sort_keys=True)
// (the SortedJson formatter). Empty input renders as "None".
func sortedJSON(raw json.RawMessage) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "None"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	var b strings.Builder
	writePyJSON(&b, v)
	return b.String()
}

// writePyJSON writes v with Python's default json.dumps separators and sorted
// object keys.
func writePyJSON(b *strings.Builder, v interface{}) {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case json.Number:
		b.WriteString(t.String())
	case string:
		enc, _ := json.Marshal(t)
		b.Write(enc)
	case []interface{}:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteString(", ")
			}
			writePyJSON(b, e)
		}
		b.WriteByte(']')
	case map[string]interface{}:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			enc, _ := json.Marshal(k)
			b.Write(enc)
			b.WriteString(": ")
			writePyJSON(b, t[k])
		}
		b.WriteByte('}')
	default:
		fmt.Fprintf(b, "%v", t)
	}
}
