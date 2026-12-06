// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// SubjectShowCmd represents the search subject show command
var SubjectShowCmd = &cobra.Command{
	Use:   "show INDEX_ID SUBJECT",
	Short: "Show data for a subject in a Globus Search index",
	Long: `Show the data for a given subject in an index.

This is subject to the visible_to access control list on the entries for that
subject. If there are one or more entries visible to the current user, they
will be displayed: in text output, the subject's entry as JSON (or the list of
its entries, when there are several), with keys in the order the service
returns them.

If there are no entries visible to the current user, a NotFound error will be
raised.

Examples:
  # Show subject details
  globus search subject show INDEX_ID my-document-id

  # Show with JSON output
  globus search subject show INDEX_ID doc123 --format json`,
	Args: cobra.ExactArgs(2),
	RunE: runSubjectShow,
}

func runSubjectShow(cmd *cobra.Command, args []string) error {
	indexID := args[0]
	subject := args[1]

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// GET /index/{id}/subject?subject=... returns the entries visible to the
	// caller; the document is kept as returned to print it as Python does.
	raw, err := getRaw(ctx, "/index/"+url.PathEscape(indexID)+"/subject", url.Values{"subject": {subject}})
	if err != nil {
		return fmt.Errorf("error getting subject: %w", err)
	}
	return printSubject(cmd.OutOrStdout(), raw)
}

// printSubject prints a subject document as the Python CLI's search subject
// show does. Text output is the subject's entry, or its list of entries when
// it has other than one, as json.dumps(..., indent=2, separators=(",", ": "))
// writes it: not sorted, so keys keep the service's order. Other formats
// print the whole document.
func printSubject(w io.Writer, raw json.RawMessage) error {
	formatter := output.NewFormatter(viper.GetString("format"), w)
	if formatter.Format != output.FormatText {
		var doc map[string]interface{}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&doc); err != nil {
			return fmt.Errorf("failed to decode subject: %w", err)
		}
		if err := formatter.FormatOutput(doc, []string{"Subject", "Entries", "Content"}); err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		return nil
	}

	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return fmt.Errorf("failed to decode subject: %w", err)
	}
	entriesRaw, ok := members["entries"]
	if !ok {
		return fmt.Errorf("subject document has no entries")
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(entriesRaw, &entries); err != nil {
		return fmt.Errorf("failed to decode subject entries: %w", err)
	}
	show := entriesRaw
	if len(entries) == 1 {
		show = entries[0]
	}
	doc, err := output.MarshalPythonOrdered(show, true)
	if err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}
	_, err = fmt.Fprintln(w, string(doc))
	return err
}
