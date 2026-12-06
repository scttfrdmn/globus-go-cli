// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// maxRunLogPageSize is the largest page of run log entries the Flows API
// returns (its limit parameter accepts 1 to 100).
const maxRunLogPageSize = 100

// runLogFields are the record and table fields of a log entry, as the Python
// CLI's show-logs command names them, with the entry keys they show.
var runLogFields = [][2]string{{"Time", "time"}, {"Code", "code"}, {"Description", "description"}}

// RunShowLogsCmd represents the flows run show-logs command
var RunShowLogsCmd = newRunShowLogsCmd()

// newRunShowLogsCmd builds the flows run show-logs command.
func newRunShowLogsCmd() *cobra.Command {
	var (
		limit   int
		offset  int
		details bool
		reverse bool
	)
	cmd := &cobra.Command{
		Use:   "show-logs RUN_ID",
		Short: "Show logs for a flow run",
		Long: `List run logs entries.

Enumerates the run log entries for a given run. Text output is a table of
each entry's time, code and description; --details shows each entry as a
record that includes its details.

Examples:
  # Show the first 100 log entries for a run
  globus flows run show-logs RUN_ID

  # Show the most recent 10 entries, with their details
  globus flows run show-logs RUN_ID --reverse --limit 10 --details

  # JSON output for scripting
  globus flows run show-logs RUN_ID --format json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 {
				return fmt.Errorf("invalid --limit %d: must be at least 1", limit)
			}
			return runFlowsRunShowLogs(cmd, args[0], limit, details, reverse)
		},
	}
	cmd.Flags().BoolVar(&details, "details", false, "Include log entry details (using a text record format)")
	cmd.Flags().BoolVar(&reverse, "reverse", false, "Reverse the order of the results")
	cmd.Flags().IntVar(&limit, "limit", 100, "The maximum number of results to return")
	cmd.Flags().IntVar(&offset, "offset", 0, "Offset for pagination")
	return cmd
}

// runLogPage is one page of GET /runs/{run_id}/log, with its entries kept as
// returned.
type runLogPage struct {
	Entries     []json.RawMessage `json:"entries"`
	HasNextPage bool              `json:"has_next_page"`
	Marker      string            `json:"marker"`
}

// runLogEntry is a log entry decoded for printing: doc for the JSON printer and
// the field values, details as the service returned it.
type runLogEntry struct {
	doc     map[string]interface{}
	details json.RawMessage
}

func runFlowsRunShowLogs(cmd *cobra.Command, runID string, limit int, details, reverse bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}
	entries, hasNext, err := collectRunLogs(ctx, client, runID, limit, reverse)
	if err != nil {
		return fmt.Errorf("error getting run logs: %w", err)
	}

	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	formatter := output.NewFormatter(viper.GetString("format"), out)
	if details {
		err = printRunLogRecords(formatter, entries)
	} else {
		output.PrintCommandHint(out, errOut, "Displaying summary data. "+
			"To see details of each event, use the --details option.\n")
		err = printRunLogTable(formatter, entries)
	}
	if err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}

	// Fetch the run to check its status, as the Python CLI does.
	raw, err := getRaw(ctx, client, "/runs/"+url.PathEscape(runID), nil)
	if err != nil {
		return fmt.Errorf("error getting run: %w", err)
	}
	var run struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return fmt.Errorf("failed to decode run: %w", err)
	}
	if run.Status == "INACTIVE" {
		output.PrintCommandNote(out, errOut, "\nNOTE: This run is INACTIVE. "+
			"No further logs will be added until it is resumed.")
	}
	if hasNext {
		output.PrintCommandHint(out, errOut, fmt.Sprintf("\nResults hidden by the current limit of %d. "+
			"To see more events, set the --limit option to a higher value.", limit))
	}
	return nil
}

// collectRunLogs follows the marker pagination of a run's log until it has
// more than limit entries or the service reports no further pages. It returns
// at most limit entries and whether more exist, as the Python CLI's
// PagingWrapper does by reading one entry ahead.
func collectRunLogs(ctx context.Context, client *core.Client, runID string, limit int, reverse bool) ([]runLogEntry, bool, error) {
	pageSize := limit + 1
	if pageSize > maxRunLogPageSize {
		pageSize = maxRunLogPageSize
	}
	query := url.Values{"limit": {strconv.Itoa(pageSize)}}
	if reverse {
		query.Set("reverse_order", "true")
	}

	var entries []runLogEntry
	for {
		raw, err := getRaw(ctx, client, "/runs/"+url.PathEscape(runID)+"/log", query)
		if err != nil {
			return nil, false, err
		}
		var page runLogPage
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, false, fmt.Errorf("failed to decode run logs: %w", err)
		}
		for _, item := range page.Entries {
			entry, err := decodeRunLogEntry(item)
			if err != nil {
				return nil, false, err
			}
			entries = append(entries, entry)
		}
		if len(entries) > limit {
			return entries[:limit], true, nil
		}
		if !page.HasNextPage || page.Marker == "" {
			return entries, false, nil
		}
		query.Set("marker", page.Marker)
	}
}

// decodeRunLogEntry decodes one log entry, keeping its details as returned.
func decodeRunLogEntry(raw json.RawMessage) (runLogEntry, error) {
	var entry runLogEntry
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&entry.doc); err != nil {
		return entry, fmt.Errorf("failed to decode run log entry: %w", err)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return entry, fmt.Errorf("failed to decode run log entry: %w", err)
	}
	entry.details = members["details"]
	if entry.details == nil {
		entry.details = json.RawMessage("null")
	}
	return entry, nil
}

// printRunLogTable prints the entries as the Python CLI does without
// --details: a Time, Code and Description table in text, and the document
// {"entries": [...]} as JSON.
func printRunLogTable(formatter *output.Formatter, entries []runLogEntry) error {
	docs := make([]map[string]interface{}, 0, len(entries))
	for _, e := range entries {
		docs = append(docs, e.doc)
	}
	switch formatter.Format {
	case output.FormatJSON:
		return formatter.FormatOutput(map[string]interface{}{"entries": docs}, nil)
	case output.FormatText:
		headers := make([]string, 0, len(runLogFields))
		for _, f := range runLogFields {
			headers = append(headers, f[0])
		}
		rows := make([][]string, 0, len(entries))
		for _, e := range entries {
			row := make([]string, 0, len(runLogFields))
			for _, f := range runLogFields {
				row = append(row, pyStr(e.doc[f[1]]))
			}
			rows = append(rows, row)
		}
		return output.PrintTable(formatter.Writer, headers, rows)
	default:
		return formatter.FormatOutput(docs, []string{"Time", "Code", "Description"})
	}
}

// printRunLogRecords prints the entries as the Python CLI does with --details,
// where each entry's details is replaced by json.dumps(details), its compact
// JSON with the service's key order: in text, one record per entry with Time,
// Code, Description and Details fields, separated by blank lines; as JSON,
// the list of entries, details being that JSON string.
func printRunLogRecords(formatter *output.Formatter, entries []runLogEntry) error {
	docs := make([]map[string]interface{}, 0, len(entries))
	for _, e := range entries {
		detailsJSON, err := output.MarshalPythonOrdered(e.details, false)
		if err != nil {
			return err
		}
		e.doc["details"] = string(detailsJSON)
		docs = append(docs, e.doc)
	}
	if formatter.Format != output.FormatText {
		return formatter.FormatOutput(docs, []string{"Time", "Code", "Description", "Details"})
	}
	w := formatter.Writer
	for i, doc := range docs {
		if i > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		fields := make([]output.RecordField, 0, len(runLogFields)+1)
		for _, f := range runLogFields {
			fields = append(fields, output.RecordField{Name: f[0], Value: pyStr(doc[f[1]])})
		}
		fields = append(fields, output.RecordField{Name: "Details", Value: doc["details"].(string)})
		if err := output.WriteRecord(w, fields); err != nil {
			return err
		}
	}
	return nil
}

// pyStr renders a value decoded from a log entry as the Python CLI's Str
// field formatter does for the scalars entries hold: a string as is, a
// missing key or null as None, and a boolean as True or False.
func pyStr(v interface{}) string {
	switch v := v.(type) {
	case nil:
		return "None"
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	default:
		return fmt.Sprint(v)
	}
}
