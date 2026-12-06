// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jmespath/go-jmespath"
)

// FormatType defines the output format
type FormatType string

const (
	// FormatText outputs in a human-readable text format
	FormatText FormatType = "text"
	// FormatJSON outputs in JSON format
	FormatJSON FormatType = "json"
	// FormatCSV outputs in CSV format (a Go CLI extension; the Python CLI has no csv)
	FormatCSV FormatType = "csv"
	// FormatUnix outputs tab-delimited rows with no header, for line-oriented
	// tools (grep/awk/cut). Mirrors the Python CLI's "unix" format.
	FormatUnix FormatType = "unix"
)

// Formatter handles formatting output in different formats
type Formatter struct {
	Format FormatType
	Writer io.Writer

	// JMESPath, when non-empty, is applied to the data (as JSON) and forces JSON
	// output — matching the Python CLI's --jmespath/--jq behavior.
	JMESPath string
}

// JMESPathHook, when set by the CLI layer, supplies the active
// --jmespath/--jq expression. It lets every command that builds a formatter via
// NewFormatter honor the global flag without threading it through each call
// site. pkg/output stays free of any CLI/viper import.
var JMESPathHook func() string

// NewFormatter creates a new formatter. If a JMESPathHook is set and returns a
// non-empty expression, the formatter applies it and forces JSON output.
func NewFormatter(format string, writer io.Writer) *Formatter {
	f := &Formatter{
		Format: parseFormat(format),
		Writer: writer,
	}
	if JMESPathHook != nil {
		if expr := JMESPathHook(); expr != "" {
			f.JMESPath = expr
			f.Format = FormatJSON
		}
	}
	return f
}

// NewFormatterWithJMESPath creates a formatter that applies a JMESPath/JQ
// expression. A non-empty expression forces JSON output.
func NewFormatterWithJMESPath(format, jmesPath string, writer io.Writer) *Formatter {
	f := NewFormatter(format, writer)
	f.JMESPath = jmesPath
	if jmesPath != "" {
		f.Format = FormatJSON
	}
	return f
}

// parseFormat maps a format string to a FormatType, defaulting to text.
func parseFormat(format string) FormatType {
	switch strings.ToLower(format) {
	case "json":
		return FormatJSON
	case "csv":
		return FormatCSV
	case "unix":
		return FormatUnix
	default:
		return FormatText
	}
}

// FormatOutput formats the given data according to the configured format
func (f *Formatter) FormatOutput(data interface{}, headers []string) error {
	// A JMESPath expression filters the data (via JSON) and forces JSON output.
	if f.JMESPath != "" {
		filtered, err := applyJMESPath(f.JMESPath, data)
		if err != nil {
			return err
		}
		return f.formatJSON(filtered)
	}

	switch f.Format {
	case FormatJSON:
		return f.formatJSON(data)
	case FormatCSV:
		return f.formatCSV(data, headers)
	case FormatUnix:
		return f.formatUnix(data, headers)
	default:
		return f.formatText(data, headers)
	}
}

// applyJMESPath round-trips data through JSON and evaluates the expression.
func applyJMESPath(expr string, data interface{}) (interface{}, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal data for jmespath: %w", err)
	}
	var generic interface{}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("failed to decode data for jmespath: %w", err)
	}
	result, err := jmespath.Search(expr, generic)
	if err != nil {
		return nil, fmt.Errorf("invalid jmespath expression %q: %w", expr, err)
	}
	return result, nil
}

// formatJSON formats the data as JSON, byte for byte as the Python CLI's JSON
// printer does (see MarshalPython), followed by a newline.
func (f *Formatter) formatJSON(data interface{}) error {
	jsonData, err := MarshalPython(data, true)
	if err != nil {
		return fmt.Errorf("failed to format JSON: %w", err)
	}
	fmt.Fprintln(f.Writer, string(jsonData))
	return nil
}

// table is data resolved into rows of cell values under a header row. A single
// map passed without headers is a record: headers holds its sorted keys and the
// one row their values.
type table struct {
	headers []string
	rows    [][]string
	record  bool
}

// resolveTable turns data into a table. A slice or array yields one row per
// element, a struct or map one row. Struct fields and map keys are matched to
// headers case-insensitively (map keys also ignoring "_", "-" and spaces, so
// "IsError" finds "is_error"). With no headers, the columns of a slice of maps
// are the sorted union of its keys, and a single map becomes a record.
func resolveTable(data interface{}, headers []string, format FormatType) (table, error) {
	value := deref(reflect.ValueOf(data))
	t := table{headers: headers}

	var items []reflect.Value
	switch value.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			items = append(items, value.Index(i))
		}
		if len(headers) == 0 {
			t.headers = mapKeyUnion(items)
		}
	case reflect.Struct:
		items = []reflect.Value{value}
	case reflect.Map:
		if len(headers) == 0 {
			t.headers = mapKeyUnion([]reflect.Value{value})
			t.record = true
		}
		items = []reflect.Value{value}
	default:
		return t, fmt.Errorf("unsupported data type for %s formatting: %v", format, value.Kind())
	}

	for _, item := range items {
		t.rows = append(t.rows, rowValues(item, t.headers))
	}
	return t, nil
}

// deref follows pointers and interfaces to the underlying value; a nil one
// yields the invalid Value.
func deref(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

// mapKeyUnion returns the sorted, de-duplicated keys of the maps among items.
func mapKeyUnion(items []reflect.Value) []string {
	seen := map[string]bool{}
	var keys []string
	for _, item := range items {
		item = deref(item)
		if item.Kind() != reflect.Map {
			continue
		}
		for _, k := range item.MapKeys() {
			name := fmt.Sprint(k.Interface())
			if !seen[name] {
				seen[name] = true
				keys = append(keys, name)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// normalizeKey folds case and drops separators, so a header such as
// "DisplayName" matches a map key such as "display_name".
var keySeparators = strings.NewReplacer("_", "", "-", "", " ", "")

func normalizeKey(s string) string { return strings.ToLower(keySeparators.Replace(s)) }

// lookupField returns the value for header in a struct or map row, or the
// invalid Value when the row has none.
func lookupField(item reflect.Value, header string) reflect.Value {
	item = deref(item)
	switch item.Kind() {
	case reflect.Struct:
		if field := item.FieldByName(header); field.IsValid() {
			return field
		}
		for j := 0; j < item.NumField(); j++ {
			if strings.EqualFold(item.Type().Field(j).Name, header) {
				return item.Field(j)
			}
		}
	case reflect.Map:
		keyType := item.Type().Key()
		if keyType.Kind() == reflect.String {
			if v := item.MapIndex(reflect.ValueOf(header).Convert(keyType)); v.IsValid() {
				return v
			}
		}
		want := normalizeKey(header)
		var match reflect.Value
		var matchKey string
		for iter := item.MapRange(); iter.Next(); {
			key := fmt.Sprint(iter.Key().Interface())
			// Pick the smallest matching key so the choice is deterministic.
			if normalizeKey(key) == want && (!match.IsValid() || key < matchKey) {
				match, matchKey = iter.Value(), key
			}
		}
		return match
	}
	return reflect.Value{}
}

// rowValues returns the cell values of a single row of tabular data.
func rowValues(item reflect.Value, headers []string) []string {
	row := make([]string, len(headers))
	for i, header := range headers {
		if field := lookupField(item, header); field.IsValid() {
			row[i] = formatValue(field)
		}
	}
	return row
}

// formatCSV formats the data as CSV
func (f *Formatter) formatCSV(data interface{}, headers []string) error {
	t, err := resolveTable(data, headers, FormatCSV)
	if err != nil {
		return err
	}

	w := csv.NewWriter(f.Writer)
	if err := w.Write(t.headers); err != nil {
		return fmt.Errorf("failed to write CSV headers: %w", err)
	}
	for _, row := range t.rows {
		if err := w.Write(row); err != nil {
			return fmt.Errorf("failed to write CSV row: %w", err)
		}
	}
	w.Flush()
	return w.Error()
}

// writeCSVRow writes a single row of CSV data
func writeCSVRow(w *csv.Writer, item reflect.Value, headers []string) error {
	return w.Write(rowValues(item, headers))
}

// formatText formats the data as a human-readable table. On a narrow
// interactive terminal (or when GLOBUS_CLI_FOLD_TABLES forces it) a table too
// wide for the terminal is folded into stacked rows; otherwise it is laid out
// in aligned columns. A record (a map passed without headers) is printed as
// aligned "key: value" lines.
func (f *Formatter) formatText(data interface{}, headers []string) error {
	t, err := resolveTable(data, headers, FormatText)
	if err == nil && t.record {
		return writeRecord(f.Writer, t)
	}
	if err == nil {
		headers = t.headers
	}
	style := textTableStyle(f.Writer)

	if err == nil && style.fold && len(headers) > 0 {
		if ft := newFoldTable(headers, t.rows).fitToWidth(style.width); ft.folded {
			return ft.writeFolded(f.Writer, style.bold)
		}
	}

	w := tabwriter.NewWriter(f.Writer, 0, 0, 2, ' ', 0)
	defer w.Flush()

	// Write headers. The dashed rule below has no tabs, so it ends the
	// header's tabwriter column block: bold escape codes in the header cells
	// cannot shift the alignment of the data rows.
	headerCells := headers
	if style.bold {
		headerCells = make([]string, len(headers))
		for i, h := range headers {
			headerCells[i] = ansiBold + h + ansiReset
		}
	}
	fmt.Fprintln(w, strings.Join(headerCells, "\t"))
	fmt.Fprintln(w, strings.Repeat("-", len(headers)*10))

	if err != nil {
		return err
	}
	for _, row := range t.rows {
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	return nil
}

// writeRecord prints a record as "key:" and value columns, one key per line.
func writeRecord(out io.Writer, t table) error {
	w := tabwriter.NewWriter(out, 0, 0, 1, ' ', 0)
	for i, key := range t.headers {
		fmt.Fprintf(w, "%s:\t%s\n", key, t.rows[0][i])
	}
	return w.Flush()
}

// formatUnix formats the data as tab-delimited rows with no header line, for
// line-oriented processing (the Python CLI's "unix" format). A record (a map
// passed without headers) is printed as "key<TAB>value" lines.
func (f *Formatter) formatUnix(data interface{}, headers []string) error {
	t, err := resolveTable(data, headers, FormatUnix)
	if err != nil {
		return err
	}
	if t.record {
		for i, key := range t.headers {
			fmt.Fprintf(f.Writer, "%s\t%s\n", key, t.rows[0][i])
		}
		return nil
	}
	for _, row := range t.rows {
		fmt.Fprintln(f.Writer, strings.Join(row, "\t"))
	}
	return nil
}

// numberType is the type of a JSON number literal decoded with UseNumber.
var numberType = reflect.TypeOf(json.Number(""))

// formatValue formats a reflect.Value as a string. A json.Number is printed
// as Python prints the number json.loads gives for it.
func formatValue(v reflect.Value) string {
	if v = deref(v); !v.IsValid() {
		return ""
	}
	if v.Type() == numberType {
		return pyNumber(json.Number(v.String()))
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		// JSON numbers decode to float64; show whole ones as integers.
		if f := v.Float(); f == math.Trunc(f) && math.Abs(f) < 1e15 {
			return strconv.FormatInt(int64(f), 10)
		}
		return strconv.FormatFloat(v.Float(), 'f', 2, 64)
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			// Handle []byte as string
			return string(v.Bytes())
		}
		// For other slices, format as comma-separated list
		var result strings.Builder
		result.WriteString("[")
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				result.WriteString(", ")
			}
			result.WriteString(formatValue(v.Index(i)))
		}
		result.WriteString("]")
		return result.String()
	case reflect.Map:
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return formatValue(keys[i]) < formatValue(keys[j]) })
		var result strings.Builder
		result.WriteString("{")
		for i, k := range keys {
			if i > 0 {
				result.WriteString(", ")
			}
			result.WriteString(formatValue(k))
			result.WriteString(": ")
			result.WriteString(formatValue(v.MapIndex(k)))
		}
		result.WriteString("}")
		return result.String()
	case reflect.Struct:
		// Handle common standard library structs
		if v.Type().String() == "time.Time" {
			// Format as string to avoid import cycle
			return fmt.Sprintf("%v", v.Interface())
		}
		return fmt.Sprintf("%+v", v.Interface())
	default:
		return fmt.Sprintf("%v", v.Interface())
	}
}
