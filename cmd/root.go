// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-cli/pkg/usage"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// statusFromError extracts an HTTP status code from an SDK API error, or 0.
func statusFromError(err error) int {
	var apiErr *core.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}

var (
	cfgFile       string
	profileName   string
	verbose       bool
	quiet         bool
	outputFormat  string
	jmesPath      string
	jqPath        string
	mapHTTPStatus string
)

// Version is overridden at build time via -ldflags (see Makefile / .goreleaser:
// it is set from `git describe --tags`). This default is only used for
// non-release builds (e.g. `go run`/`go install` without ldflags), so it is a
// clearly-non-release placeholder rather than a stale release number.
var Version = "dev"

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "globus",
	Short: "Globus CLI - Command line interface for Globus services",
	Long: `Globus CLI - A command line interface for interacting with Globus services.

This CLI provides access to Globus services including Auth, Transfer, Search,
Groups, Flows, Compute, and Timers. It is designed to be a fast, modern
alternative to the Python-based Globus CLI.

Basic Usage:
  globus auth login                  Log in to Globus
  globus auth whoami                 Show current user information
  globus transfer endpoint list      List available Globus endpoints
  globus transfer ls ENDPOINT:PATH   List files on an endpoint
  globus transfer cp SOURCE DEST     Transfer files between endpoints
  globus transfer task show TASK_ID  Show status of a transfer task

Configuration:
  The CLI stores its configuration in ~/.globus-cli/ directory.
  You can use multiple profiles with the --profile flag.

Output Formats:
  Most commands support different output formats using the -F/--format flag:
  -F text                            Human-readable text (default)
  -F json                            JSON format for programmatic use
  -F unix                            Tab-delimited, no header (line-oriented tools)
  --jmespath / --jq EXPR             Filter JSON output with a JMESPath expression
  --map-http-status "404=50,..."     Map HTTP error statuses to process exit codes

For more information and examples, visit:
https://github.com/scttfrdmn/globus-go-cli`,
	Version: Version,
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() *cobra.Command {
	return rootCmd
}

// ExecuteCmd executes the root command.
func ExecuteCmd() error {
	prepareTree(rootCmd)
	return rootCmd.Execute()
}

var prepareOnce sync.Once

// prepareTree prepares the tree under root, once (see prepare).
func prepareTree(root *cobra.Command) {
	prepareOnce.Do(func() { prepare(root) })
}

// prepare makes the tree under root report errors as the Python CLI does:
// RunE errors through its exception hooks (see wrapRunE), and usage errors
// (bad options and arguments, an unknown command) as click reports them
// (see reportUsageErrors). Neither prints cobra's usage block.
func prepare(root *cobra.Command) {
	wrapRunE(root)
	reportUsageErrors(root)
}

// wrapRunE makes every RunE in the tree under c set SilenceUsage before it
// runs, check the logins the command requires first (see requireLogins),
// and pass its error through errhooks.Handle: API errors from every
// service, and the CLI's own authentication-requirement errors, print as the
// Python CLI prints them and exit with its status.
//
// Other errors are left for cobra to print as "Error: MESSAGE", exit status
// 1. That is what click prints for a ClickException, the error type Python
// commands raise for their own failures. The Python CLI prints any other
// exception (a ValueError, say) as "TypeName: MESSAGE", exit status 1,
// which has no counterpart for a Go error.
func wrapRunE(c *cobra.Command) {
	if run := c.RunE; run != nil {
		c.RunE = func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			if err := requireLogins(cmd); err != nil {
				return errhooks.Handle(cmd, err)
			}
			return errhooks.Handle(cmd, run(cmd, args))
		}
	}
	for _, child := range c.Commands() {
		wrapRunE(child)
	}
}

// groupAnnotation marks a group that reportUsageErrors gave a RunE.
const groupAnnotation = "globus-go-cli/click-group"

// reportUsageErrors makes the tree under root report usage errors as
// click 8.4 does in the Python CLI (see package usage), with exit status
// 2 and no cobra usage block: bad options (usage.FlagError) and arguments
// (usage.Validate), a required option not given, and, through
// usage.Group, an unknown command or a group run without one.
//
// A group's RunE only stands in for click's Group.invoke: its help keeps
// the layout of a command that can't run (no "globus endpoint [flags]"
// line).
func reportUsageErrors(root *cobra.Command) {
	root.SilenceUsage = true
	root.SetFlagErrorFunc(usage.FlagError)
	usageFunc := root.UsageFunc()
	root.SetUsageFunc(func(c *cobra.Command) error {
		if c.Annotations[groupAnnotation] == "true" {
			run := c.RunE
			c.RunE = nil
			defer func() { c.RunE = run }()
		}
		return usageFunc(c)
	})
	validateUsage(root)
}

// validateUsage wraps the Args of every command in the tree under c in
// usage.Validate, and makes usage.Group the RunE of every group (and, with
// no Args, lets it take any arguments, so cobra leaves an unknown command
// to usage.Group).
func validateUsage(c *cobra.Command) {
	switch {
	case c.Runnable():
		c.Args = usage.Validate(c.Args)
	case c.HasSubCommands():
		if c.Args == nil {
			c.Args = cobra.ArbitraryArgs
		}
		c.RunE = usage.Group
		if c.Annotations == nil {
			c.Annotations = map[string]string{}
		}
		c.Annotations[groupAnnotation] = "true"
	}
	for _, child := range c.Commands() {
		validateUsage(child)
	}
}

// ExitCode runs the root command and returns the process exit code (see
// exitCodeFor). The error (if any) is also returned so the caller can inspect
// it; cobra (or the command) has already printed it.
func ExitCode() (int, error) {
	prepareTree(rootCmd)
	err := rootCmd.Execute()
	return exitCodeFor(err, mapHTTPStatus), err
}

// exitCodeFor returns the process exit code for a command's error, honoring
// the --map-http-status spec: success yields 0; an error carrying an HTTP
// status that the user mapped yields the mapped code; an
// output.ExitStatusError (an error errhooks.Handle or package usage
// reported) yields its status (e.g. 4 for unmet authentication
// requirements, 2 for a usage error, as in the Python CLI); any other
// error yields 1.
func exitCodeFor(err error, spec string) int {
	if err == nil {
		return 0
	}
	if statusMap, perr := output.ParseHTTPStatusMap(spec); perr == nil {
		if code, ok := output.ExitCodeForError(wrapHTTPStatus(err), statusMap); ok {
			return code
		}
	}
	var statusErr *output.ExitStatusError
	if errors.As(err, &statusErr) {
		return statusErr.Status
	}
	return 1
}

// httpStatusError adapts an SDK error (which exposes its status via a
// StatusCode field) to output.HTTPStatusError.
type httpStatusError struct {
	err    error
	status int
}

func (e httpStatusError) Error() string   { return e.err.Error() }
func (e httpStatusError) HTTPStatus() int { return e.status }

// wrapHTTPStatus wraps err so its HTTP status (if any) is discoverable by
// output.ExitCodeForError. Returns err unchanged if no status is found.
func wrapHTTPStatus(err error) error {
	if s := statusFromError(err); s != 0 {
		return httpStatusError{err: err, status: s}
	}
	return err
}

func init() {
	cobra.OnInitialize(initConfig)

	// Let every command's formatter honor the global --jmespath/--jq flag.
	output.JMESPathHook = EffectiveJMESPath

	// Global flags. These mirror the Python Globus CLI so scripts are portable:
	//   -F/--format [unix|json|text], --jmespath/--jq, --map-http-status, --quiet.
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.globus-cli/config.yaml)")
	// No -p shorthand: it collides with per-command flags (e.g. `mkdir -p`), and
	// the Python CLI has no -p for profile either (it uses GLOBUS_PROFILE).
	rootCmd.PersistentFlags().StringVar(&profileName, "profile", "default", "CLI profile to use (also settable via GLOBUS_PROFILE)")
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "control level of output, make it more verbose")
	rootCmd.PersistentFlags().BoolVar(&quiet, "quiet", false, "suppress non-essential output (higher precedence than --verbose)")
	rootCmd.PersistentFlags().StringVarP(&outputFormat, "format", "F", "text", "output format: unix, json, or text")
	rootCmd.PersistentFlags().StringVar(&jmesPath, "jmespath", "", "a JMESPath expression to apply to json output; forces json format")
	rootCmd.PersistentFlags().StringVar(&jqPath, "jq", "", "alias for --jmespath")
	rootCmd.PersistentFlags().StringVar(&mapHTTPStatus, "map-http-status", "", "map HTTP statuses to exit codes, e.g. \"404=50,403=51\"")

	// Bind flags to viper
	_ = viper.BindPFlag("profile", rootCmd.PersistentFlags().Lookup("profile"))
	_ = viper.BindPFlag("verbose", rootCmd.PersistentFlags().Lookup("verbose"))
	_ = viper.BindPFlag("quiet", rootCmd.PersistentFlags().Lookup("quiet"))
	_ = viper.BindPFlag("format", rootCmd.PersistentFlags().Lookup("format"))
	_ = viper.BindPFlag("jmespath", rootCmd.PersistentFlags().Lookup("jmespath"))
	_ = viper.BindPFlag("map_http_status", rootCmd.PersistentFlags().Lookup("map-http-status"))

	// Add service commands
	addServiceCommands()
}

// initConfig reads in config file and ENV variables if set.
func initConfig() {
	if cfgFile != "" {
		// Use config file from the flag.
		viper.SetConfigFile(cfgFile)
	} else {
		// Find home directory.
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error determining home directory: %v\n", err)
			os.Exit(1)
		}

		// Create the config directory if it doesn't exist
		configDir := filepath.Join(home, ".globus-cli")
		if err := os.MkdirAll(configDir, 0700); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating config directory: %v\n", err)
			os.Exit(1)
		}

		// Search for config in .globus-cli directory
		viper.AddConfigPath(configDir)
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")

		// Create tokens directory if it doesn't exist
		tokensDir := filepath.Join(configDir, "tokens")
		if err := os.MkdirAll(tokensDir, 0700); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating tokens directory: %v\n", err)
			os.Exit(1)
		}

		// Create profiles directory if it doesn't exist
		profilesDir := filepath.Join(configDir, "profiles")
		if err := os.MkdirAll(profilesDir, 0700); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating profiles directory: %v\n", err)
			os.Exit(1)
		}
	}

	// If a config file is found, read it in.
	if err := viper.ReadInConfig(); err == nil {
		if verbose {
			fmt.Fprintf(os.Stderr, "Using config file: %s\n", viper.ConfigFileUsed())
		}
	}

	// Environment variable support
	viper.SetEnvPrefix("GLOBUS")
	viper.AutomaticEnv() // read in environment variables that match

	// Honor GLOBUS_PROFILE (the Python CLI's profile-switching env var) when the
	// --profile flag was left at its default.
	if env := os.Getenv("GLOBUS_PROFILE"); env != "" && !rootCmd.PersistentFlags().Changed("profile") {
		profileName = env
		viper.Set("profile", env)
	}
}

// EffectiveJMESPath returns the JMESPath expression from either --jmespath or
// its --jq alias (--jmespath wins if both are set).
func EffectiveJMESPath() string {
	if jmesPath != "" {
		return jmesPath
	}
	return jqPath
}

// OutputFormat returns the resolved output format string.
func OutputFormat() string { return viper.GetString("format") }

// MapHTTPStatus returns the raw --map-http-status spec.
func MapHTTPStatus() string { return mapHTTPStatus }

// addServiceCommands adds all commands to the root command.
//
// The command tree is flat, matching the Python Globus CLI: auth and transfer
// operations live at the top level (globus login, globus ls, globus task show,
// globus endpoint ...) rather than nested under a service group. Services that
// the Python CLI also groups (group, search, flows, timer) remain groups, as
// does the Go-only compute extension and config.
func addServiceCommands() {
	// Flat auth commands (globus login/logout/whoami/...).
	addAuthCommands(rootCmd)

	// Flat transfer commands (globus ls/mkdir/rm/transfer/task/endpoint/...).
	addTransferCommands(rootCmd)

	// Grouped services (already flat-compatible with the Python CLI) and Go
	// extensions.
	rootCmd.AddCommand(
		getGroupCommand(),
		getTimerCommand(),
		getSearchCommand(),
		getFlowsCommand(),
		getComputeCommand(),
		getEndpointManagerCommand(),
		getCollectionCommand(),
		getGCSCommand(),
		getGCPCommand(),
		getProjectCommand(),
		getAPICommand(),
		getConfigCommand(),
		getCLIProfileListCommand(),
		getListCommandsCommand(),
		getUpdateCommand(),
		getVersionCommand(),
	)
}
