// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package auth

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/config"
	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
	"github.com/scttfrdmn/globus-go-cli/pkg/identity"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-cli/pkg/usage"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// SessionCmd returns the `session` command group, matching the Python Globus
// CLI's `globus session` (show / update / consent).
func SessionCmd() *cobra.Command {
	sessionCmd := &cobra.Command{
		Use:   "session",
		Short: "Commands for managing your Globus Auth session",
		Long: `Commands for inspecting and updating your Globus Auth session.

A session records which of your identities have authenticated and when — the
basis for high-assurance ("session boundary") access decisions.`,
	}

	sessionCmd.AddCommand(sessionShowCmd(), sessionUpdateCmd(), sessionConsentCmd())
	return sessionCmd
}

// loadClientCreds returns the configured client ID/secret for the current
// profile (native client by default).
func loadClientCreds() (clientID, clientSecret string, err error) {
	clientCfg, err := config.LoadClientConfig()
	if err != nil {
		return "", "", fmt.Errorf("failed to load client configuration: %w", err)
	}
	return clientCfg.ClientID, clientCfg.ClientSecret, nil
}

// sessionConsentCmd returns the `session consent` command: it runs the login
// flow requesting one or more explicit scopes, granting those consents.
func sessionConsentCmd() *cobra.Command {
	var timerDataAccess []string
	cmd := &cobra.Command{
		Use:   "consent [SCOPES]...",
		Short: "Add specific consents to your session",
		Long: `Update your current CLI auth session by authenticating with a specific scope
or set of scopes. Use this when a command needs a consent you have not yet
granted (e.g. a collection's data_access scope).

--timer-data-access COLLECTION_ID requests, as in Python, the Timers scope
with a dependent Transfer scope that carries the collection's data_access
scope, the consent a timer needs to transfer data on the collection. As in
Python, the login also requests the Globus Auth login scopes.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			scopes := consentScopes(args, timerDataAccess)
			if len(scopes) == 0 {
				return usage.Error(cmd, "You must provide either SCOPES or at least one scope-defining option.")
			}
			profile := viper.GetString("profile")
			clientID, clientSecret, err := loadClientCreds()
			if err != nil {
				return err
			}
			stored, err := globusauth.SessionLogin(cmd.Context(), profile, clientID, clientSecret, scopes, nil)
			if err != nil {
				return fmt.Errorf("session consent failed: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Consent granted; stored tokens for %d resource server(s).\n", len(stored))
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&timerDataAccess, "timer-data-access", nil, "This is a shorthand for specifying a Globus Timer data_access scope, a type of consent needed for a timer to access certain collections.")
	return cmd
}

// consentScopes returns the scopes session consent requests, as Python's
// does: the SCOPES arguments (each without the single quotes cmd.exe
// leaves around it), then, for timerDataAccess, the Timers scope with
// their data_access scopes (see globusauth.TimerScope). Unless there are
// none, Python's run_login_flow then adds each Globus Auth login scope not
// already given, as it does for every login.
func consentScopes(args, timerDataAccess []string) []string {
	scopes := make([]string, 0, len(args)+1)
	for _, arg := range args {
		scopes = append(scopes, unquoteCmdpromptSingleQuotes(arg))
	}
	if len(timerDataAccess) > 0 {
		scopes = append(scopes, globusauth.TimerScope(timerDataAccess...))
	}
	if len(scopes) == 0 {
		return nil
	}
	authScope, _ := globusauth.Scope(globusauth.ServiceAuth)
	for _, s := range strings.Fields(authScope) {
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	return scopes
}

// unquoteCmdpromptSingleQuotes is the Python CLI's
// unquote_cmdprompt_single_quotes: it removes a leading and a trailing
// single quote when arg has both, which cmd.exe passes on as typed.
func unquoteCmdpromptSingleQuotes(arg string) string {
	if len(arg) >= 2 && arg[0] == '\'' && arg[len(arg)-1] == '\'' {
		return arg[1 : len(arg)-1]
	}
	return arg
}

// sessionAuthClient returns the Auth client session show looks identities
// up with. It is a variable so tests can point it at a mock server.
var sessionAuthClient identity.ClientFunc = getClient

// sessionZone is the time zone session show renders auth times in: the
// local zone. It is a variable so tests can fix it.
var sessionZone = time.Local

// sessionAuthTime renders an authentication's auth_time as Python's session
// show does: local time, strftime("%Y-%m-%d %H:%M %Z").
func sessionAuthTime(authTime int64) string {
	return time.Unix(authTime, 0).In(sessionZone).Format("2006-01-02 15:04 MST")
}

// sessionShowCmd returns the `session show` command.
func sessionShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show your current Globus Auth session",
		Long: `Show the identities that have authenticated in your current Globus Auth
session and when each authenticated. The session is read by introspecting
your Auth token, after refreshing it if it has expired.

` + introspectClientHelp,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			// Introspect the stored Auth token; an inactive one is an error.
			intro, err := introspectLogin(ctx, &auth.IntrospectOptions{Include: "session_info"})
			if err != nil {
				return fmt.Errorf("failed to introspect session: %w", err)
			}

			// For JSON/unix or a --jq expression, emit the raw session_info.
			format := viper.GetString("format")
			formatter := output.NewFormatter(format, cmd.OutOrStdout())
			if formatter.Format == output.FormatJSON || formatter.Format == output.FormatUnix {
				return formatter.FormatOutput(intro.SessionInfo, nil)
			}

			// As Python: a Username, ID, Auth Time table of the session's
			// identities, usernames looked up in Auth (None when Auth does not
			// know the identity), after a hint pointing at whoami.
			var ids []string
			if intro.SessionInfo != nil {
				for id := range intro.SessionInfo.Authentications {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			names := identity.NewNames(ctx, true, sessionAuthClient)
			names.Add(ids...)
			rows := make([]map[string]interface{}, 0, len(ids))
			for _, id := range ids {
				username := names.Username(id)
				if err := names.Err(); err != nil {
					return err
				}
				if username == id {
					username = "None"
				}
				rows = append(rows, map[string]interface{}{
					"username":  username,
					"id":        id,
					"auth_time": sessionAuthTime(intro.SessionInfo.Authentications[id].AuthTime),
				})
			}
			output.PrintCommandHint(cmd.OutOrStdout(), cmd.ErrOrStderr(),
				"For information on your primary identity or full identity set see\n  globus whoami\n")
			return formatter.FormatOutput(rows, []string{"Username", "ID", "Auth Time"})
		},
	}
}
