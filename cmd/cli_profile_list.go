// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// defaultProfile is the profile used when neither --profile nor GLOBUS_PROFILE
// is set. Its tokens live in ~/.globus-cli/tokens/default.json.
const defaultProfile = "default"

// getCLIProfileListCommand returns the `cli-profile-list` command, matching the
// Python Globus CLI's `globus cli-profile-list`.
//
// Python lists the namespaces in its token database: one per GLOBUS_PROFILE
// (per GLOBUS_SDK_ENVIRONMENT), plus one per GLOBUS_CLI_CLIENT_ID used for
// client-credentials logins. The Go CLI keeps one token file per profile
// (~/.globus-cli/tokens/<profile>.json), always talks to the production
// environment, and has no client-credentials login, so only the
// GLOBUS_PROFILE table applies. The default profile is listed by its Go name,
// "default", where Python shows "None".
func getCLIProfileListCommand() *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:   "cli-profile-list",
		Short: "List all CLI profiles which have been used",
		Long: `List all CLI profiles which have been used.

These are the values for GLOBUS_PROFILE (or --profile) which have stored
login tokens under ~/.globus-cli/tokens. The current profile is marked "->".`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			profiles, err := globusauth.Profiles()
			if err != nil {
				return fmt.Errorf("failed to list profiles: %w", err)
			}
			if len(profiles) == 0 {
				return nil
			}

			current := viper.GetString("profile")
			if current == "" {
				current = defaultProfile
			}

			// The default profile sorts first, as in Python.
			ordered := make([]string, 0, len(profiles))
			for _, p := range profiles {
				if p == defaultProfile {
					ordered = append(ordered, p)
				}
			}
			for _, p := range profiles {
				if p != defaultProfile {
					ordered = append(ordered, p)
				}
			}

			headers := []string{"", "GLOBUS_PROFILE", "is_default"}
			if all {
				headers = append(headers, "GLOBUS_SDK_ENVIRONMENT")
			}
			rows := make([][]string, 0, len(ordered))
			for _, p := range ordered {
				indicator := ""
				if p == current {
					indicator = "-> "
				}
				isDefault := "False"
				if p == defaultProfile {
					isDefault = "True"
				}
				row := []string{indicator, p, isDefault}
				if all {
					row = append(row, "production")
				}
				rows = append(rows, row)
			}
			printPythonTable(cmd.OutOrStdout(), headers, rows)
			return nil
		},
	}

	// Hidden, as in Python: also list other environments. The Go CLI only uses
	// production, so this just adds the environment column.
	cmd.Flags().BoolVar(&all, "all", false, "show profiles for all environments")
	_ = cmd.Flags().MarkHidden("all")

	return cmd
}

// printPythonTable renders rows the way the Python CLI's (unfolded) table
// printer does: cells left-justified to the column width and joined with
// " | ", under a header row and a "-+-" separator row.
func printPythonTable(w io.Writer, headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], len(cell))
		}
	}

	line := func(cells []string) string {
		padded := make([]string, len(cells))
		for i, cell := range cells {
			padded[i] = cell + strings.Repeat(" ", widths[i]-len(cell))
		}
		return strings.Join(padded, " | ")
	}

	fmt.Fprintln(w, line(headers))
	dashes := make([]string, len(widths))
	for i, width := range widths {
		dashes[i] = strings.Repeat("-", width)
	}
	fmt.Fprintln(w, strings.Join(dashes, "-+-"))
	for _, row := range rows {
		fmt.Fprintln(w, line(row))
	}
}
