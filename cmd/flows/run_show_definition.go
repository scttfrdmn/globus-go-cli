// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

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

// RunShowDefinitionCmd represents the flows run show-definition command
var RunShowDefinitionCmd = &cobra.Command{
	Use:   "show-definition RUN_ID",
	Short: "Show a run's flow definition and input schema",
	Long: `Show the flow definition and input schema used to start a given run.

The run's definition document (its flow_id, definition and input_schema) is
printed as JSON, with keys in the order the service returns them.

Examples:
  # Show flow definition for a run
  globus flows run show-definition RUN_ID`,
	Args: cobra.ExactArgs(1),
	RunE: runFlowsRunShowDefinition,
}

func runFlowsRunShowDefinition(cmd *cobra.Command, args []string) error {
	runID := uuidArg(args[0])

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rawClient(ctx)
	if err != nil {
		return err
	}
	raw, err := getRaw(ctx, client, "/runs/"+url.PathEscape(runID)+"/definition", nil)
	if err != nil {
		return fmt.Errorf("error getting run definition: %w", forRun(ctx, err, runID))
	}
	return printRunDefinition(cmd.OutOrStdout(), raw)
}

// printRunDefinition prints the run definition document as the Python CLI's
// display(response, text_mode=display.JSON, sort_json_keys=False) does: in
// text and JSON output, json.dumps(data, indent=2), keeping the service's key
// order, which for a flow definition is the order its author wrote. Other
// formats, and a --jmespath expression, go through the formatter.
func printRunDefinition(w io.Writer, raw json.RawMessage) error {
	formatter := output.NewFormatter(viper.GetString("format"), w)
	if formatter.JMESPath == "" && (formatter.Format == output.FormatText || formatter.Format == output.FormatJSON) {
		doc, err := output.MarshalPythonOrdered(raw, true)
		if err != nil {
			return fmt.Errorf("error formatting output: %w", err)
		}
		_, err = fmt.Fprintln(w, string(doc))
		return err
	}
	var doc map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("failed to decode run definition: %w", err)
	}
	if err := formatter.FormatOutput(doc, nil); err != nil {
		return fmt.Errorf("error formatting output: %w", err)
	}
	return nil
}
