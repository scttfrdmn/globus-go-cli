// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package usage

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// setColumns makes the terminal n columns wide for the test.
func setColumns(t *testing.T, n int) {
	t.Helper()
	orig := columns
	columns = func() int { return n }
	t.Cleanup(func() { columns = orig })
}

// TestFormatUsage checks usage lines against Python's: click's
// HelpFormatter.write_usage, which fills them with Python's
// textwrap.TextWrapper and click's own _handle_long_word.
func TestFormatUsage(t *testing.T) {
	for _, tc := range []struct {
		prog, args string
		width      int
		want       string
	}{
		{"globus ls", "[OPTIONS] ENDPOINT_ID[:PATH]", 78, "Usage: globus ls [OPTIONS] ENDPOINT_ID[:PATH]"},
		{"globus ls", "[OPTIONS] ENDPOINT_ID[:PATH]", 50, "Usage: globus ls [OPTIONS] ENDPOINT_ID[:PATH]"},
		{"globus endpoint user-credential create s3",
			"[OPTIONS] ENDPOINT_ID STORAGE_GATEWAY GLOBUS_IDENTITY LOCAL_USERNAME S3_KEY_ID S3_SECRET_KEY", 78,
			"Usage: globus endpoint user-credential create s3 [OPTIONS] ENDPOINT_ID\n" +
				"                                                 STORAGE_GATEWAY\n" +
				"                                                 GLOBUS_IDENTITY\n" +
				"                                                 LOCAL_USERNAME S3_KEY_ID\n" +
				"                                                 S3_SECRET_KEY"},
		// A word wider than a whole line is cut. click's _handle_long_word
		// puts at least one character of it on the full line (Python's
		// textwrap puts none, and starts it on the next line).
		{"globus endpoint user-credential create from-json", "[OPTIONS] ENDPOINT_ID [JSON_FILE|JSON|file:JSON_FILE]", 78,
			"Usage: globus endpoint user-credential create from-json [OPTIONS] ENDPOINT_ID [\n" +
				"                                                        JSON_FILE|JSON|file:JS\n" +
				"                                                        ON_FILE]"},
		{"globus x", "[OPTIONS] " + strings.Repeat("A", 106), 50,
			"Usage: globus x [OPTIONS] " + strings.Repeat("A", 24) + "\n" +
				strings.Repeat(" ", 16) + strings.Repeat("A", 34) + "\n" +
				strings.Repeat(" ", 16) + strings.Repeat("A", 34) + "\n" +
				strings.Repeat(" ", 16) + strings.Repeat("A", 14)},
		// Fewer than 20 columns after the prefix: the args go below it.
		{"globus endpoint user-credential create from-json", "[OPTIONS] ENDPOINT_ID [JSON_FILE|JSON|file:JSON_FILE]", 60,
			"Usage: globus endpoint user-credential create from-json \n" +
				"           [OPTIONS] ENDPOINT_ID\n" +
				"           [JSON_FILE|JSON|file:JSON_FILE]"},
		{"globus gcs collection create guest", "[OPTIONS] MAPPED_COLLECTION_ID COLLECTION_BASE_PATH DISPLAY_NAME", 94,
			"Usage: globus gcs collection create guest [OPTIONS] MAPPED_COLLECTION_ID COLLECTION_BASE_PATH\n" +
				"                                          DISPLAY_NAME"},
	} {
		if got := formatUsage(tc.prog, tc.args, tc.width); got != tc.want {
			t.Errorf("formatUsage(%q, %d):\n got  %q\n want %q", tc.prog, tc.width, got, tc.want)
		}
	}
}

// tree returns a root "globus" with a group "group" holding the command
// "cmd ARG [OTHER]".
func tree() (root, group, cmd *cobra.Command) {
	root = &cobra.Command{Use: "globus"}
	group = &cobra.Command{Use: "group", Short: "A group", Long: "A group of commands."}
	cmd = &cobra.Command{Use: "cmd ARG [OTHER]", RunE: func(*cobra.Command, []string) error { return nil }}
	group.AddCommand(cmd)
	root.AddCommand(group)
	return root, group, cmd
}

func TestLineAndWidth(t *testing.T) {
	_, group, cmd := tree()
	setColumns(t, 80)
	if got, want := Line(cmd), "Usage: globus group cmd [OPTIONS] ARG [OTHER]"; got != want {
		t.Errorf("Line(cmd) = %q, want %q", got, want)
	}
	if got, want := Line(group), "Usage: globus group [OPTIONS] COMMAND [ARGS]..."; got != want {
		t.Errorf("Line(group) = %q, want %q", got, want)
	}
	for _, tc := range []struct{ cols, cmd, group int }{
		{80, 78, 78},
		{40, 50, 50},
		{99, 97, 78},
		{120, 94, 78}, // a command's max_content_width is 80% of 100 columns or more
		{200, 158, 78},
	} {
		setColumns(t, tc.cols)
		if got := width(cmd); got != tc.cmd {
			t.Errorf("%d columns: command width %d, want %d", tc.cols, got, tc.cmd)
		}
		if got := width(group); got != tc.group {
			t.Errorf("%d columns: group width %d, want %d", tc.cols, got, tc.group)
		}
	}
}

func TestColumns(t *testing.T) {
	t.Setenv("COLUMNS", "132")
	if got := columns(); got != 132 {
		t.Errorf("COLUMNS=132: columns() = %d", got)
	}
	// Tests' standard output is not a terminal.
	t.Setenv("COLUMNS", "nonsense")
	if got := columns(); got != 80 {
		t.Errorf("COLUMNS=nonsense: columns() = %d, want 80", got)
	}
}

// run executes root with args and returns stdout, stderr and the error.
func run(t *testing.T, root *cobra.Command, args ...string) (string, string, error) {
	t.Helper()
	setColumns(t, 80)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), errOut.String(), err
}

// prepared is tree with usage errors reported as cmd.reportUsageErrors
// reports them.
func prepared() (root, group, cmd *cobra.Command) {
	root, group, cmd = tree()
	root.SilenceUsage = true
	root.SetFlagErrorFunc(FlagError)
	cmd.Args = Validate(cobra.RangeArgs(1, 2))
	group.RunE = Group
	return root, group, cmd
}

func TestErrorsExitWithStatus2(t *testing.T) {
	root, _, _ := prepared()
	_, _, err := run(t, root, "group", "cmd")
	var status *output.ExitStatusError
	if !errors.As(err, &status) || status.Status != ExitStatus || ExitStatus != 2 {
		t.Errorf("error %#v, want exit status 2", err)
	}
}

func TestFlagErrors(t *testing.T) {
	root, _, cmd := prepared()
	fs := cmd.Flags()
	fs.IntP("num", "n", 0, "a number")
	fs.Float64("ratio", 0, "a float")
	fs.BoolP("yes", "y", false, "a flag")
	fs.String("name", "", "a string")
	fs.StringSlice("list", nil, "a list")
	fs.String("named", "", "deprecated")
	_ = fs.MarkDeprecated("named", "use --name")
	const usage = "Usage: globus group cmd [OPTIONS] ARG [OTHER]\n\nError: "
	for _, tc := range []struct {
		args []string
		msg  string
	}{
		// The deprecated --named is not suggested.
		{[]string{"--nme"}, "No such option '--nme'. (Did you mean one of: '--name', '--num', '--yes'?)"},
		{[]string{"--nam=x"}, "No such option '--nam'. (Did you mean one of: '--name', '--num'?)"},
		{[]string{"--rato"}, "No such option '--rato'. Did you mean '--ratio'?"},
		{[]string{"--zzz"}, "No such option '--zzz'."},
		// click suggests no short options.
		{[]string{"-z"}, "No such option '-z'."},
		{[]string{"-yz"}, "No such option '-z'."},
		{[]string{"-nz"}, "Invalid value for '-n' / '--num': 'z' is not a valid integer."},
		{[]string{"---name"}, "No such option '---name'. (Did you mean one of: '--name', '--num'?)"},
		{[]string{"--name"}, "Option '--name' requires an argument."},
		{[]string{"-n"}, "Option '-n' requires an argument."},
		{[]string{"--num", "x"}, "Invalid value for '-n' / '--num': 'x' is not a valid integer."},
		{[]string{"-n", "1.5"}, "Invalid value for '-n' / '--num': '1.5' is not a valid integer."},
		{[]string{"--ratio", "x"}, "Invalid value for '--ratio': 'x' is not a valid float."},
		{[]string{"--num", "it's"}, `Invalid value for '-n' / '--num': "it's" is not a valid integer.`},
		{[]string{"--yes=maybe"}, "Option '--yes' does not take a value."},
		{[]string{"--help=x"}, "Option '--help' does not take a value."},
		{[]string{"--list", `"a`}, `Invalid value for '--list': parse error on line 1, column 3: extraneous or missing " in quoted-field`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, errOut, err := run(t, root, append([]string{"group", "cmd"}, tc.args...)...)
			if want := usage + tc.msg + "\n"; out != "" || errOut != want {
				t.Errorf("stdout %q\nstderr\n got  %q\n want %q", out, errOut, want)
			}
			if !errors.As(err, new(*output.ExitStatusError)) {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestArgErrors(t *testing.T) {
	setColumns(t, 80)
	methods := func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(2)(cmd, args); err != nil {
			return err
		}
		if args[0] != "get" {
			return fmt.Errorf("invalid METHOD %q", args[0])
		}
		return nil
	}
	shell := func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(1)(cmd, args); err != nil {
			return err
		}
		if args[0] != "bash" {
			return fmt.Errorf("invalid argument %q", args[0])
		}
		return nil
	}
	for _, tc := range []struct {
		use      string
		validate cobra.PositionalArgs
		args     []string
		msg      string
	}{
		{"cmd A B", cobra.ExactArgs(2), []string{"-v"}, "Missing argument 'A'."},
		{"cmd A B", cobra.ExactArgs(2), []string{"a"}, "Missing argument 'B'."},
		{"cmd A B", cobra.ExactArgs(2), []string{"a", "b", "c"}, "Got unexpected extra argument (c)"},
		{"cmd A B", cobra.ExactArgs(2), []string{"a", "b", "c", "d"}, "Got unexpected extra arguments (c d)"},
		// What the validator accepts decides, not the brackets.
		{"cmd A [B]", cobra.ExactArgs(2), []string{"a"}, "Missing argument '[B]'."},
		{"cmd A", cobra.RangeArgs(1, 2), []string{"a", "b", "c"}, "Got unexpected extra argument (c)"},
		{"cmd SCOPE [SCOPE...]", cobra.MinimumNArgs(1), []string{"-v"}, "Missing argument 'SCOPE'."},
		{"cmd", cobra.NoArgs, []string{"x", "y"}, "Got unexpected extra arguments (x y)"},
		// A validator of the values too: cmd.Use decides what is missing.
		{"cmd METHOD PATH", methods, []string{"-v"}, "Missing argument 'METHOD'."},
		{"cmd METHOD PATH", methods, []string{"get"}, "Missing argument 'PATH'."},
		{"cmd METHOD PATH", methods, []string{"get", "/", "x"}, "Got unexpected extra argument (x)"},
		{"cmd METHOD PATH", methods, []string{"put", "/"}, `invalid METHOD "put"`},
		{"cmd [bash|zsh]", shell, []string{"-v"}, "Missing argument '[bash|zsh]'."},
		{"cmd [bash|zsh]", shell, []string{"zsh"}, `invalid argument "zsh"`},
		{"cmd [bash|zsh]", shell, []string{"bash", "zsh"}, "Got unexpected extra argument (zsh)"},
		// No validator: cmd.Use's.
		{"cmd", nil, []string{"x"}, "Got unexpected extra argument (x)"},
		{"cmd A [B]", nil, []string{"-v"}, "Missing argument 'A'."},
		{"cmd A [B]", nil, []string{"a", "b", "c"}, "Got unexpected extra argument (c)"},
	} {
		t.Run(tc.use+" "+strings.Join(tc.args, " "), func(t *testing.T) {
			root := &cobra.Command{Use: "globus"}
			root.SilenceUsage = true
			root.PersistentFlags().BoolP("verbose", "v", false, "")
			cmd := &cobra.Command{Use: tc.use, Args: Validate(tc.validate), RunE: func(*cobra.Command, []string) error { return nil }}
			root.AddCommand(cmd)
			_, errOut, err := run(t, root, append([]string{"cmd"}, tc.args...)...)
			want := Line(cmd) + "\n\nError: " + tc.msg + "\n"
			if errOut != want || !errors.As(err, new(*output.ExitStatusError)) {
				t.Errorf("error %v, stderr\n got  %q\n want %q", err, errOut, want)
			}
		})
	}
	// Every argument a nil validator's Use names is accepted.
	for _, tc := range []struct {
		use  string
		args []string
	}{
		{"cmd [VALUES...]", nil},
		{"cmd [VALUES...]", []string{"a", "b", "c"}},
		{"cmd [IDENTITY_OR_DOMAIN]...", []string{"a", "b"}},
		{"cmd TASK_ID...", []string{"a", "b"}},
		{"cmd A [B]", []string{"a", "b"}},
	} {
		cmd := &cobra.Command{Use: tc.use}
		if err := Validate(nil)(cmd, tc.args); err != nil {
			t.Errorf("%q %q: %v", tc.use, tc.args, err)
		}
	}
}

// TestMissingWithNothingGivenPrintsHelp checks that a command run with no
// arguments or options at all prints what is missing and its help, as the
// Python CLI's GlobusCommand does.
func TestMissingWithNothingGivenPrintsHelp(t *testing.T) {
	root, _, cmd := prepared()
	cmd.Long = "The command."
	cmd.Flags().String("name", "", "a name")
	_ = cmd.MarkFlagRequired("name")
	help, _, _ := run(t, root, "group", "cmd", "--help")
	resetFlags(cmd)

	_, errOut, err := run(t, root, "group", "cmd")
	if want := "Missing argument 'ARG'.\n\n" + help; errOut != want || !errors.As(err, new(*output.ExitStatusError)) {
		t.Errorf("error %v, stderr\n got  %q\n want %q", err, errOut, want)
	}
	if !strings.HasPrefix(help, "The command.\n\nUsage:\n  globus group cmd ARG [OTHER] [flags]") {
		t.Errorf("help %q", help)
	}
	resetFlags(cmd)

	// A required option, once the arguments are given.
	_, errOut, _ = run(t, root, "group", "cmd", "a")
	if want := "Usage: globus group cmd [OPTIONS] ARG [OTHER]\n\nError: Missing option '--name'.\n"; errOut != want {
		t.Errorf("stderr\n got  %q\n want %q", errOut, want)
	}
}

// resetFlags undoes the options a run of cmd set.
func resetFlags(cmd *cobra.Command) {
	for _, f := range []string{"help", "name", "verbose"} {
		if fl := cmd.Flags().Lookup(f); fl != nil {
			_ = fl.Value.Set(fl.DefValue)
			fl.Changed = false
		}
	}
}

func TestRequiredAndExclusiveOptions(t *testing.T) {
	root, _, cmd := prepared()
	fs := cmd.Flags()
	for _, name := range []string{"zeta", "alpha", "a", "b", "c", "x", "y"} {
		fs.Bool(name, false, "")
	}
	fs.StringP("key", "k", "", "")
	// The first required option cmd defines, not the first by name.
	_ = cmd.MarkFlagRequired("zeta")
	_ = cmd.MarkFlagRequired("alpha")
	cmd.MarkFlagsMutuallyExclusive("x", "y")
	cmd.MarkFlagsMutuallyExclusive("a", "b", "c")
	const usage = "Usage: globus group cmd [OPTIONS] ARG [OTHER]\n\nError: "
	for _, tc := range []struct {
		args []string
		msg  string
	}{
		{[]string{"arg"}, "Missing option '--zeta'."},
		{[]string{"arg", "--zeta"}, "Missing option '--alpha'."},
		{[]string{"arg", "--zeta", "--alpha", "--y", "--x"}, "--x and --y are mutually exclusive"},
		{[]string{"arg", "--zeta", "--alpha", "--c", "--a"}, "--a, --b, and --c are mutually exclusive"},
	} {
		for _, f := range []string{"zeta", "alpha", "a", "b", "c", "x", "y"} {
			fl := fs.Lookup(f)
			_ = fl.Value.Set("false")
			fl.Changed = false
		}
		_, errOut, _ := run(t, root, append([]string{"group", "cmd"}, tc.args...)...)
		if want := usage + tc.msg + "\n"; errOut != want {
			t.Errorf("%q: stderr\n got  %q\n want %q", tc.args, errOut, want)
		}
	}
	_ = cmd.MarkFlagRequired("key")
	if f := fs.Lookup("key"); f != nil {
		if got := optionHint(f); got != "'-k' / '--key'" {
			t.Errorf("optionHint = %q", got)
		}
	}
	if got := wordList([]string{"--a"}); got != "--a" {
		t.Errorf("wordList = %q", got)
	}
}

func TestGroup(t *testing.T) {
	root, group, _ := prepared()
	group.PersistentFlags().Bool("flag", false, "")
	help, _, _ := run(t, root, "group", "--help")
	group.Flags().Lookup("help").Changed = false
	_ = group.Flags().Lookup("help").Value.Set("false")

	// Nothing: the group's help, on stderr.
	out, errOut, err := run(t, root, "group")
	if out != "" || errOut != help || !errors.As(err, new(*output.ExitStatusError)) {
		t.Errorf("error %v, stdout %q, stderr\n got  %q\n want %q", err, out, errOut, help)
	}
	// The help still goes to stdout afterwards.
	if group.OutOrStdout() != root.OutOrStdout() {
		t.Error("the group kept the help's writer")
	}

	_, errOut, _ = run(t, root, "group", "--flag")
	if want := "Usage: globus group [OPTIONS] COMMAND [ARGS]...\n\nError: Missing command.\n"; errOut != want {
		t.Errorf("options only: stderr\n got  %q\n want %q", errOut, want)
	}
	_ = group.Flags().Lookup("flag").Value.Set("false")
	group.Flags().Lookup("flag").Changed = false

	_, errOut, _ = run(t, root, "group", "cnd")
	if want := "Usage: globus group [OPTIONS] COMMAND [ARGS]...\n\nError: No such command 'cnd'.\n"; errOut != want {
		t.Errorf("no such command: stderr\n got  %q\n want %q", errOut, want)
	}

	group.Annotations = map[string]string{SuggestCommandsAnnotation: "true"}
	group.AddCommand(&cobra.Command{Use: "command", Aliases: []string{"cmds"}, RunE: func(*cobra.Command, []string) error { return nil }})
	_, errOut, _ = run(t, root, "group", "cnd")
	if want := "Usage: globus group [OPTIONS] COMMAND [ARGS]...\n\nError: No such command 'cnd'. (Did you mean one of: 'cmd', 'command'?)\n"; errOut != want {
		t.Errorf("suggestions: stderr\n got  %q\n want %q", errOut, want)
	}
}

func TestOwnOut(t *testing.T) {
	root, group, _ := tree()
	if ownOut(root) != nil || ownOut(group) != nil {
		t.Error("no writers set: ownOut should be nil")
	}
	var a, b bytes.Buffer
	root.SetOut(&a)
	if ownOut(root) != &a || ownOut(group) != nil {
		t.Error("root's writer")
	}
	group.SetOut(&b)
	if ownOut(group) != &b {
		t.Error("group's writer")
	}
	if sameWriter(nil, nil) || !sameWriter(&a, &a) || sameWriter(&a, &b) {
		t.Error("sameWriter")
	}
}
