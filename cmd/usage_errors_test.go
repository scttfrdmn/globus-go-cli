// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// runRoot runs the CLI's root command with args as ExitCode does, and
// returns its stdout, stderr and exit status. The terminal is 80 columns
// wide and HOME is a temporary directory.
func runRoot(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GLOBUS_PROFILE", "")
	t.Setenv("COLUMNS", "80")
	prepareTree(rootCmd)
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	rootCmd.SetArgs(args)
	defer func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		resetTree(rootCmd)
	}()
	code := exitCodeFor(rootCmd.Execute(), "")
	return out.String(), errOut.String(), code
}

// resetTree undoes what a run of the tree under c leaves behind for the
// next: the options it was given, and the reported errors it silenced.
func resetTree(c *cobra.Command) {
	c.SilenceErrors = false
	reset := func(f *pflag.Flag) {
		if !f.Changed {
			return
		}
		if s, ok := f.Value.(pflag.SliceValue); ok {
			var def []string
			if d := strings.Trim(f.DefValue, "[]"); d != "" {
				def = strings.Split(d, ",")
			}
			_ = s.Replace(def)
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	c.Flags().VisitAll(reset)
	c.PersistentFlags().VisitAll(reset)
	for _, child := range c.Commands() {
		resetTree(child)
	}
}

// TestUsageErrors runs the CLI with bad options and arguments and checks
// that each prints what Python globus-cli 3.45.0 (click 8.4) prints, on
// stderr, and exits with status 2.
func TestUsageErrors(t *testing.T) {
	const ls = "Usage: globus ls [OPTIONS] ENDPOINT_ID[:PATH]\n\nError: "
	const taskList = "Usage: globus task list [OPTIONS]\n\nError: "
	for _, tc := range []struct {
		args   []string
		stderr string
	}{
		// An unknown option, with click's suggestions for a long one.
		{[]string{"ls", "--foo"}, ls + "No such option '--foo'. Did you mean '--format'?\n"},
		{[]string{"ls", "--recursiv", "ep"}, ls + "No such option '--recursiv'. Did you mean '--recursive'?\n"},
		{[]string{"ls", "--zzz"}, ls + "No such option '--zzz'.\n"},
		{[]string{"ls", "-x"}, ls + "No such option '-x'.\n"},
		{[]string{"--foo"}, "Usage: globus [OPTIONS] COMMAND [ARGS]...\n\nError: No such option '--foo'. Did you mean '--format'?\n"},
		// An option without its value.
		{[]string{"task", "list", "--limit"}, taskList + "Option '--limit' requires an argument.\n"},
		{[]string{"task", "list", "-F"}, taskList + "Option '-F' requires an argument.\n"},
		// A value of the wrong type, and one for a flag.
		{[]string{"task", "list", "--limit", "x"}, taskList + "Invalid value for '--limit': 'x' is not a valid integer.\n"},
		{[]string{"ls", "--long=x", "ep"}, ls + "Option '--long' does not take a value.\n"},
		// A missing argument (run with nothing at all: see below), and
		// extra ones.
		{[]string{"ls", "-l"}, ls + "Missing argument 'ENDPOINT_ID[:PATH]'.\n"},
		{[]string{"ls", "a", "b"}, ls + "Got unexpected extra argument (b)\n"},
		{[]string{"whoami", "x", "y"}, "Usage: globus whoami [OPTIONS]\n\nError: Got unexpected extra arguments (x y)\n"},
		// A command with no Args validator takes what its Use names.
		{[]string{"login", "x"}, "Usage: globus login [OPTIONS]\n\nError: Got unexpected extra argument (x)\n"},
		// login's --gcs (Python's GCSEndpointType) and --flow (click.UUID).
		{[]string{"login", "--gcs", "foo"}, "Usage: globus login [OPTIONS]\n\nError: Invalid value for '--gcs': Endpoint ID (foo) is not a valid UUID\n"},
		{[]string{"login", "--gcs", "4c3a8d2e-5f61-4b7a-9e0c-2d1f3a4b5c6d:"},
			"Usage: globus login [OPTIONS]\n\nError: Invalid value for '--gcs': Collection ID () is not a valid UUID\n"},
		{[]string{"login", "--gcs", "a:b:c"},
			"Usage: globus login [OPTIONS]\n\nError: Invalid value for '--gcs': Invalid GCS Specification. Must be supplied in the form <endpoint_id>[:<collection_id>]\n"},
		{[]string{"login", "--flow", " nope "}, "Usage: globus login [OPTIONS]\n\nError: Invalid value for '--flow': 'nope' is not a valid UUID.\n"},
		// session consent needs a scope, from SCOPES or an option.
		{[]string{"session", "consent"},
			"Usage: globus session consent [OPTIONS] [SCOPES]...\n\nError: You must provide either SCOPES or at least one scope-defining option.\n"},
		// A required option.
		{[]string{"group", "create", "-F", "json"}, "Usage: globus group create [OPTIONS]\n\nError: Missing option '--name'.\n"},
		// Mutually exclusive options.
		{[]string{"group", "policies", "set", "GID", "--high-assurance", "--no-high-assurance"},
			"Usage: globus group policies set [OPTIONS] GROUP_ID\n\nError: --high-assurance and --no-high-assurance are mutually exclusive\n"},
		// An unknown command: click suggests none, as the Python CLI's
		// groups load their commands lazily, except in `globus api`.
		{[]string{"lss"}, "Usage: globus [OPTIONS] COMMAND [ARGS]...\n\nError: No such command 'lss'.\n"},
		{[]string{"endpoint", "lss"}, "Usage: globus endpoint [OPTIONS] COMMAND [ARGS]...\n\nError: No such command 'lss'.\n"},
		{[]string{"api", "tranfer"}, "Usage: globus api [OPTIONS] COMMAND [ARGS]...\n\nError: No such command 'tranfer'. Did you mean 'transfer'?\n"},
		// A group with options but no command.
		{[]string{"endpoint", "-F", "json"}, "Usage: globus endpoint [OPTIONS] COMMAND [ARGS]...\n\nError: Missing command.\n"},
		{[]string{"-F", "json"}, "Usage: globus [OPTIONS] COMMAND [ARGS]...\n\nError: Missing command.\n"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runRoot(t, tc.args...)
			if stdout != "" || stderr != tc.stderr || code != 2 {
				t.Errorf("exit %d, stdout %q\nstderr\n got  %q\n want %q", code, stdout, stderr, tc.stderr)
			}
		})
	}
}

// TestUsageErrorsPrintHelp checks the usage errors click answers with the
// command's help, on stderr, exiting with status 2: a group run with
// nothing (click's NoArgsIsHelpError), and a command run with nothing that
// misses an argument or option (the Python CLI's GlobusCommand).
func TestUsageErrorsPrintHelp(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{nil, ""},
		{[]string{"endpoint"}, ""},
		{[]string{"endpoint", "role"}, ""},
		{[]string{"ls"}, "Missing argument 'ENDPOINT_ID[:PATH]'.\n\n"},
		{[]string{"task", "show"}, "Missing argument 'TASK_ID'.\n\n"},
		{[]string{"group", "create"}, "Missing option '--name'.\n\n"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			help, _, code := runRoot(t, append(tc.args, "--help")...)
			if code != 0 || !strings.Contains(help, "Usage:") {
				t.Fatalf("--help: exit %d, %q", code, help)
			}
			stdout, stderr, code := runRoot(t, tc.args...)
			if want := tc.message + help; stdout != "" || stderr != want || code != 2 {
				t.Errorf("exit %d, stdout %q\nstderr\n got  %q\n want %q", code, stdout, stderr, want)
			}
		})
	}
}

// TestGroupHelpUnchanged checks that a group's help still describes a
// command that can't run, though usage.Group is its RunE.
func TestGroupHelpUnchanged(t *testing.T) {
	help, _, _ := runRoot(t, "endpoint", "--help")
	if !strings.Contains(help, "Usage:\n  globus endpoint [command]\n") || strings.Contains(help, "globus endpoint [flags]") {
		t.Errorf("endpoint --help:\n%s", help)
	}
	if c, _, _ := rootCmd.Find([]string{"endpoint"}); c.RunE == nil {
		t.Error("endpoint lost its RunE")
	}
}

func TestUsageErrorExitStatus(t *testing.T) {
	_, _, code := runRoot(t, "ls", "--foo")
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	// A usage error has no HTTP status for --map-http-status to map.
	if code := exitCodeFor(errUsage(t), "400=50"); code != 2 {
		t.Errorf("mapped: exit %d, want 2", code)
	}
}

// errUsage returns the error a usage error returns.
func errUsage(t *testing.T) error {
	t.Helper()
	root := &cobra.Command{Use: "globus"}
	root.AddCommand(&cobra.Command{Use: "cmd", RunE: func(*cobra.Command, []string) error { return nil }})
	prepare(root)
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"cmd", "x"})
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return root.Execute()
}
