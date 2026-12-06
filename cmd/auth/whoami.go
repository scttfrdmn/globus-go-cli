// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// missingIdentitySet is Python's message when userinfo has no identity_set,
// i.e. the Auth token lacks the view_identity_set scope.
const missingIdentitySet = "Your current login does not have the consents required " +
	"to view your full identity set. Please log in again " +
	"to agree to the required consents."

// userInfoFailed is what Python's whoami prints when userinfo fails with an
// Auth API error.
const userInfoFailed = "Unable to get user information. Please try logging in again."

// userInfoConfig returns the Auth client config whoami calls userinfo with. It
// is a variable so tests can point it at a mock server.
var userInfoConfig = defaultUserInfoConfig

// defaultUserInfoConfig is the production userInfoConfig: the current
// profile's stored Auth token.
func defaultUserInfoConfig(ctx context.Context) (*core.Config, error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to load client configuration: %w", err)
	}
	cfg, err := globusauth.AuthClientConfig(ctx, viper.GetString("profile"), clientCfg.ClientID, clientCfg.ClientSecret)
	if err != nil {
		return nil, fmt.Errorf("not logged in: %w", err)
	}
	return cfg, nil
}

// WhoamiCmd returns the whoami command
func WhoamiCmd() *cobra.Command {
	var linkedIdentities bool

	whoamiCmd := &cobra.Command{
		Use:   "whoami",
		Short: "Show the currently logged-in identity",
		Long: `Display information for the currently logged-in user.

Note: this output is not affected by sessions in any way. For information on
which of your identities are in session use 'globus session show'.

If no options are given the default output is just the preferred username of
the logged in identity.

If --linked-identities is given the output will be each username in the
logged-in user's identity set. The identity set comes from Globus Auth's
userinfo, which includes it only if you consented to view it when you logged
in; log in again if whoami says the consent is missing.

If --verbose is given, the Username, Name, ID and Email fields are output,
either in a record format or a table format if --linked-identities is also
given.

Examples:
  globus whoami -v
  globus whoami --linked-identities`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return whoami(cmd, linkedIdentities)
		},
	}

	whoamiCmd.Flags().BoolVar(&linkedIdentities, "linked-identities", false, "Also show identities linked to the currently logged-in primary identity.")

	return whoamiCmd
}

// whoami prints the caller's userinfo as Python globus-cli does: by default
// the preferred username, with -v a record, and with -F json the whole
// document. --linked-identities prints userinfo's identity_set instead (the
// usernames, a table with -v, or the list with -F json).
func whoami(cmd *cobra.Command, linked bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	doc, err := fetchUserInfo(ctx)
	if err != nil {
		// As in Python, an Auth error (a failed token refresh too) most
		// likely means the login is stale: a message on stderr, and exit
		// 1. Other errors go to the error hooks.
		var apiErr *core.APIError
		if errors.As(err, &apiErr) {
			fmt.Fprintln(cmd.ErrOrStderr(), userInfoFailed)
			cmd.SilenceErrors = true
			return &output.ExitStatusError{Status: 1, Err: err}
		}
		return err
	}

	out := cmd.OutOrStdout()
	output.PrintCommandHint(out, cmd.ErrOrStderr(),
		"For information on which identities are in session see\n  globus session show\n")

	formatter := output.NewFormatter(viper.GetString("format"), out)
	verbose := viper.GetBool("verbose") && !viper.GetBool("quiet")
	fields := []struct{ name, key string }{
		{"Username", "preferred_username"}, {"Name", "name"}, {"ID", "sub"}, {"Email", "email"},
	}

	if !linked {
		switch {
		case formatter.Format != output.FormatText:
			return formatter.FormatOutput(doc, nil)
		case verbose:
			record := make([][2]string, len(fields))
			for i, f := range fields {
				record[i] = [2]string{f.name, pyStr(doc[f.key])}
			}
			printRecord(out, record)
		default:
			username, _ := doc["preferred_username"].(string)
			fmt.Fprintln(out, username)
		}
		return nil
	}

	identities, ok := doc["identity_set"].([]interface{})
	if !ok {
		// Python's KeyError path: a message on stderr, and success.
		fmt.Fprintln(cmd.ErrOrStderr(), missingIdentitySet)
		return nil
	}
	switch {
	case formatter.Format != output.FormatText:
		return formatter.FormatOutput(identities, nil)
	case verbose:
		// The identity_set fields are named "username", not
		// "preferred_username".
		fields[0].key = "username"
		headers := make([]string, len(fields))
		for i, f := range fields {
			headers[i] = f.name
		}
		rows := make([][]string, len(identities))
		for i, identity := range identities {
			entry, _ := identity.(map[string]interface{})
			rows[i] = make([]string, len(fields))
			for j, f := range fields {
				rows[i][j] = pyStr(entry[f.key])
			}
		}
		return output.PrintTable(out, headers, rows)
	default:
		usernames := make([]string, len(identities))
		for i, identity := range identities {
			entry, _ := identity.(map[string]interface{})
			usernames[i], _ = entry["username"].(string)
		}
		fmt.Fprintln(out, strings.Join(usernames, "\n"))
		return nil
	}
}

// fetchUserInfo returns Globus Auth's userinfo document (GET
// /v2/oauth2/userinfo) as decoded JSON. It is kept generic rather than
// decoded into auth.UserInfo so -F json prints every field Auth returned,
// nulls included, and text output can render a null as Python does.
func fetchUserInfo(ctx context.Context) (map[string]interface{}, error) {
	cfg, err := userInfoConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://auth.globus.org/v2"
	}
	client, err := core.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create auth client: %w", err)
	}

	var doc map[string]interface{}
	if err := client.DoRequest(ctx, http.MethodGet, "/oauth2/userinfo", nil, nil, &doc); err != nil {
		return nil, fmt.Errorf("failed to get user information: %w", err)
	}
	return doc, nil
}

// pyStr renders a JSON value as the Python CLI's default field formatter
// does: null, or a missing key, is "None".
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

// printRecord prints key/value pairs as an aligned record, like the Python
// CLI's RECORD text mode: each key and its colon padded to the longest key
// plus two.
func printRecord(w io.Writer, fields [][2]string) {
	width := 0
	for _, f := range fields {
		width = max(width, len(f[0]))
	}
	for _, f := range fields {
		fmt.Fprintf(w, "%-*s%s\n", width+2, f[0]+":", f[1])
	}
}
