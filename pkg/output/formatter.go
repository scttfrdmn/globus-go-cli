// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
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

// formatJSON formats the data as JSON
func (f *Formatter) formatJSON(data interface{}) error {
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to format JSON: %w", err)
	}
	fmt.Fprintln(f.Writer, string(jsonData))
	return nil
}

// formatCSV formats the data as CSV
func (f *Formatter) formatCSV(data interface{}, headers []string) error {
	w := csv.NewWriter(f.Writer)
	defer w.Flush()

	// Write headers
	if err := w.Write(headers); err != nil {
		return fmt.Errorf("failed to write CSV headers: %w", err)
	}

	// Write data
	value := reflect.ValueOf(data)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}

	switch value.Kind() {
	case reflect.Slice:
		for i := 0; i < value.Len(); i++ {
			item := value.Index(i)
			if err := writeCSVRow(w, item, headers); err != nil {
				return err
			}
		}
	case reflect.Struct:
		if err := writeCSVRow(w, value, headers); err != nil {
			return err
		}
	case reflect.Map:
		itemsField := value.FieldByName("Items")
		if itemsField.IsValid() && itemsField.Kind() == reflect.Slice {
			for i := 0; i < itemsField.Len(); i++ {
				item := itemsField.Index(i)
				if err := writeCSVRow(w, item, headers); err != nil {
					return err
				}
			}
		} else {
			if err := writeCSVRow(w, value, headers); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unsupported data type for CSV formatting: %v", value.Kind())
	}

	return nil
}

// writeCSVRow writes a single row of CSV data
func writeCSVRow(w *csv.Writer, item reflect.Value, headers []string) error {
	if item.Kind() == reflect.Pointer {
		item = item.Elem()
	}

	row := make([]string, len(headers))
	for i, header := range headers {
		field := item.FieldByName(header)
		if !field.IsValid() {
			// Try case-insensitive match
			for j := 0; j < item.NumField(); j++ {
				if strings.EqualFold(item.Type().Field(j).Name, header) {
					field = item.Field(j)
					break
				}
			}
		}

		if field.IsValid() {
			row[i] = formatValue(field)
		}
	}

	return w.Write(row)
}

// formatText formats the data as a human-readable table. On a narrow
// interactive terminal (or when GLOBUS_CLI_FOLD_TABLES forces it) a table too
// wide for the terminal is folded into stacked rows; otherwise it is laid out
// in aligned columns.
func (f *Formatter) formatText(data interface{}, headers []string) error {
	rows, rowsErr := textRows(data, headers)
	style := textTableStyle(f.Writer)

	if rowsErr == nil && style.fold && len(headers) > 0 {
		if table := newFoldTable(headers, rows).fitToWidth(style.width); table.folded {
			return table.writeFolded(f.Writer, style.bold)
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

	if rowsErr != nil {
		return rowsErr
	}
	for _, row := range rows {
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	return nil
}

// textRows extracts the cell values for each table row of data: every element
// of a slice, or the value itself for a struct.
func textRows(data interface{}, headers []string) ([][]string, error) {
	value := reflect.ValueOf(data)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}

	var rows [][]string
	switch value.Kind() {
	case reflect.Slice:
		for i := 0; i < value.Len(); i++ {
			rows = append(rows, textRowValues(value.Index(i), headers))
		}
	case reflect.Struct:
		rows = append(rows, textRowValues(value, headers))
	case reflect.Map:
		itemsField := value.FieldByName("Items")
		if itemsField.IsValid() && itemsField.Kind() == reflect.Slice {
			for i := 0; i < itemsField.Len(); i++ {
				rows = append(rows, textRowValues(itemsField.Index(i), headers))
			}
		} else {
			rows = append(rows, textRowValues(value, headers))
		}
	default:
		return nil, fmt.Errorf("unsupported data type for text formatting: %v", value.Kind())
	}
	return rows, nil
}

// formatUnix formats the data as tab-delimited rows with no header line, for
// line-oriented processing (the Python CLI's "unix" format).
func (f *Formatter) formatUnix(data interface{}, headers []string) error {
	value := reflect.ValueOf(data)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}

	writeRow := func(item reflect.Value) {
		if item.Kind() == reflect.Pointer {
			item = item.Elem()
		}
		cols := make([]string, len(headers))
		for i, header := range headers {
			field := item.FieldByName(header)
			if !field.IsValid() && item.Kind() == reflect.Struct {
				for j := 0; j < item.NumField(); j++ {
					if strings.EqualFold(item.Type().Field(j).Name, header) {
						field = item.Field(j)
						break
					}
				}
			}
			if field.IsValid() {
				cols[i] = formatValue(field)
			}
		}
		fmt.Fprintln(f.Writer, strings.Join(cols, "\t"))
	}

	switch value.Kind() {
	case reflect.Slice:
		for i := 0; i < value.Len(); i++ {
			writeRow(value.Index(i))
		}
	case reflect.Struct:
		writeRow(value)
	default:
		return fmt.Errorf("unsupported data type for unix formatting: %v", value.Kind())
	}
	return nil
}

// textRowValues returns the cell values of a single row of tabular text data
func textRowValues(item reflect.Value, headers []string) []string {
	if item.Kind() == reflect.Pointer {
		item = item.Elem()
	}

	rowValues := make([]string, len(headers))
	for i, header := range headers {
		field := item.FieldByName(header)
		if !field.IsValid() {
			// Try case-insensitive match
			for j := 0; j < item.NumField(); j++ {
				if strings.EqualFold(item.Type().Field(j).Name, header) {
					field = item.Field(j)
					break
				}
			}
		}

		if field.IsValid() {
			rowValues[i] = formatValue(field)
		}
	}

	return rowValues
}

// formatValue formats a reflect.Value as a string
func formatValue(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', 2, 64)
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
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
		var result strings.Builder
		result.WriteString("{")
		iter := v.MapRange()
		first := true
		for iter.Next() {
			if !first {
				result.WriteString(", ")
			}
			first = false
			result.WriteString(formatValue(iter.Key()))
			result.WriteString(": ")
			result.WriteString(formatValue(iter.Value()))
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
