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
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/gcs"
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

// displayResult renders the result envelope of a GCS operation whose Python
// command prints one of the envelope's fields (its code or message): text and
// -F unix print text, and -F json the whole envelope.
func displayResult(cmd *cobra.Command, resp *gcs.GCSResponse, text string) error {
	f := formatter(cmd)
	if f.Format == output.FormatJSON {
		return f.FormatOutput(resultDoc(resp), nil)
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), text)
	return err
}

// resultDoc is the GCS result envelope as a generic JSON value, so that -F
// json prints it with sorted keys like the Python CLI.
func resultDoc(resp *gcs.GCSResponse) interface{} {
	raw, err := json.Marshal(resp)
	if err != nil {
		return resp
	}
	return genericJSON(raw, resp)
}

// unpackedDoc is what globus-sdk-python's UnpackingGCSResponse.data holds, and
// so what the Python CLI prints for -F json: the first object in the
// envelope's data whose DATA_TYPE is "<datatype>#<version>", as GCS sent it,
// or the whole envelope when there is none.
func unpackedDoc(resp *gcs.GCSResponse, datatype string) interface{} {
	for _, raw := range resp.Data {
		var probe struct {
			DataType string `json:"DATA_TYPE"`
		}
		if json.Unmarshal(raw, &probe) != nil {
			continue
		}
		if name, _, ok := strings.Cut(probe.DataType, "#"); ok && name == datatype {
			return genericJSON(raw, raw)
		}
	}
	return resultDoc(resp)
}

// genericJSON decodes raw into a generic JSON value (numbers kept as written),
// or returns fallback if raw does not decode.
func genericJSON(raw []byte, fallback interface{}) interface{} {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return fallback
	}
	return v
}

// setAdditional sets key in a request document's AdditionalFields, allocating
// the map. It carries the values the typed (omitempty) fields cannot send: an
// explicit null (nil), "" and [].
func setAdditional(fields *map[string]interface{}, key string, value interface{}) {
	if *fields == nil {
		*fields = map[string]interface{}{}
	}
	(*fields)[key] = value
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

// fuzzyBool renders a boolean like the Python CLI's FuzzyBool formatter, which
// treats absent or null as false.
func fuzzyBool(b *bool) string { return pyBool(boolPtr(boolValue(b))) }

// intOrNone renders an optional integer, or "None" when absent or null.
func intOrNone(n *int) string {
	if n == nil {
		return "None"
	}
	return strconv.Itoa(*n)
}

// orNone renders an empty string as "None", like the Python CLI renders null.
func orNone(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

// joinList renders a string list like the Python CLI's Array formatter
// (comma-delimited): "None" when absent or null, "" when empty.
func joinList(vals []string) string {
	if vals == nil {
		return "None"
	}
	return strings.Join(vals, ",")
}

// sortedList is joinList over a sorted copy (the SortedArray formatter).
func sortedList(vals []string) string {
	if vals == nil {
		return "None"
	}
	c := make([]string, len(vals))
	copy(c, vals)
	sort.Strings(c)
	return joinList(c)
}

// jsonPresent reports whether raw holds a JSON value other than null (the
// Python CLI's filter_fields hides absent and null fields alike).
func jsonPresent(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && !bytes.Equal(t, []byte("null"))
}

// pyDate renders a date or timestamp like the Python CLI's Date formatter:
// dates as given, timestamps as "YYYY-MM-DD HH:MM:SS" (converted to local
// time when they carry a zone), and "None" when absent or null. Values it
// cannot parse are printed as given.
func pyDate(s string) string {
	if s == "" {
		return "None"
	}
	if d, err := time.Parse("2006-01-02", s); err == nil {
		return d.Format("2006-01-02")
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Local().Format("2006-01-02 15:04:05")
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02 15:04:05")
		}
	}
	return s
}

// networkUse renders a network use level with its preferred and max values
// like the Python CLI's NetworkUseFormatter: "Preferred: P, Max: M" for a
// custom level, the level's name for the others, and Python's rendering of
// the three values when they fit neither shape.
func networkUse(level string, preferred, max *int) string {
	switch {
	case level == "custom" && preferred != nil && max != nil:
		return fmt.Sprintf("Preferred: %d, Max: %d", *preferred, *max)
	case level != "" && level != "custom":
		return level
	}
	name := "None"
	if level != "" {
		name = "'" + level + "'"
	}
	return fmt.Sprintf("[%s, %s, %s]", name, intOrNone(preferred), intOrNone(max))
}

// itoaNonZero renders a non-zero int, or "" for zero.
func itoaNonZero(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// connectorName renders a connector ID like the Python CLI's
// ConnectorIdFormatter, which looks it up in the SDK's ConnectorTable.
func connectorName(id string) string {
	if id == "" {
		return ""
	}
	if c, ok := gcs.LookupConnector(id); ok {
		return c.Name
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
