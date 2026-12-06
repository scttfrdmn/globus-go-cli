// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package usage

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// mutuallyExclusiveAnnotation is the flag annotation
// cobra.Command.MarkFlagsMutuallyExclusive sets: the names of each group
// the flag is in, space-separated.
const mutuallyExclusiveAnnotation = "cobra_annotation_mutually_exclusive"

// FlagError is a cobra FlagErrorFunc that reports err, an error parsing
// cmd's options, as click's parser reports it:
//
//   - an unknown option: "No such option '--foo'.", with up to three
//     close long options, as "Did you mean '--format'?" (click suggests
//     none for an unknown short option);
//   - an option without its value: "Option '--limit' requires an
//     argument.";
//   - a value for an option that takes none: "Option '--long' does not
//     take a value.";
//   - a value of the wrong type: "Invalid value for '--limit': 'x' is not
//     a valid integer.".
func FlagError(cmd *cobra.Command, err error) error {
	var (
		notExist      *pflag.NotExistError
		syntax        *pflag.InvalidSyntaxError
		valueRequired *pflag.ValueRequiredError
		invalid       *pflag.InvalidValueError
	)
	switch {
	case errors.As(err, &notExist):
		if notExist.GetSpecifiedShortnames() != "" {
			return noSuchOption(cmd, "-"+notExist.GetSpecifiedName())
		}
		return noSuchOption(cmd, "--"+notExist.GetSpecifiedName())
	case errors.As(err, &syntax):
		// "---foo", or "--=x": click looks the option up as typed (up to "=").
		name, _, _ := strings.Cut(syntax.GetSpecifiedFlag(), "=")
		return noSuchOption(cmd, name)
	case errors.As(err, &valueRequired):
		name := "--" + valueRequired.GetSpecifiedName()
		if valueRequired.GetSpecifiedShortnames() != "" {
			name = "-" + valueRequired.GetSpecifiedName()
		}
		return Error(cmd, fmt.Sprintf("Option %s requires an argument.", output.PyRepr(name)))
	case errors.As(err, &invalid):
		return invalidValue(cmd, invalid)
	}
	return Error(cmd, err.Error())
}

// noSuchOption reports name as click's NoSuchOption: for a long option,
// with the close long options of cmd.
func noSuchOption(cmd *cobra.Command, name string) error {
	msg := fmt.Sprintf("No such option %s.", output.PyRepr(name))
	if strings.HasPrefix(name, "--") {
		msg += didYouMean(closeMatches(name, longOptions(cmd)))
	}
	return Error(cmd, msg)
}

// longOptions returns cmd's long options ("--name"), hidden ones too, as
// click's parser holds them; deprecated ones are this CLI's own, and left
// out.
func longOptions(cmd *cobra.Command) []string {
	var names []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Deprecated == "" {
			names = append(names, "--"+f.Name)
		}
	})
	return names
}

// invalidValue reports e, a value cmd's option rejected, as click does: a
// flag (a boolean or counting option) takes no value, and an integer or a
// float option a number.
func invalidValue(cmd *cobra.Command, e *pflag.InvalidValueError) error {
	f := e.GetFlag()
	var msg string
	switch f.Value.Type() {
	case "bool", "boolfunc", "count":
		return Error(cmd, fmt.Sprintf("Option %s does not take a value.", output.PyRepr("--"+f.Name)))
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		msg = output.PyRepr(e.GetValue()) + " is not a valid integer."
	case "float32", "float64":
		msg = output.PyRepr(e.GetValue()) + " is not a valid float."
	default:
		msg = errors.Unwrap(e).Error()
	}
	return Error(cmd, fmt.Sprintf("Invalid value for %s: %s", optionHint(f), msg))
}

// optionHint names f as click's Option.get_error_hint does: each of its
// option strings quoted, joined by " / ".
func optionHint(f *pflag.Flag) string {
	if f.Shorthand != "" && f.ShorthandDeprecated == "" {
		return fmt.Sprintf("'-%s' / '--%s'", f.Shorthand, f.Name)
	}
	return fmt.Sprintf("'--%s'", f.Name)
}

// checkFlags reports, after its arguments, what cobra checks of cmd's
// options before RunE, as the Python CLI reports it: a required option
// not given (the first, in the order cmd defines them) as click's
// MissingParameter, "Missing option '--name'." (see Missing), and two
// mutually exclusive options given as its mutex_option_group does, "--a
// and --b are mutually exclusive".
func checkFlags(cmd *cobra.Command, args []string) error {
	fs := cmd.Flags()
	sorted := fs.SortFlags
	fs.SortFlags = false
	var missing *pflag.Flag
	groups := map[string]int{}
	fs.VisitAll(func(f *pflag.Flag) {
		if req := f.Annotations[cobra.BashCompOneRequiredFlag]; missing == nil && len(req) > 0 && req[0] == "true" && !f.Changed {
			missing = f
		}
		for _, g := range f.Annotations[mutuallyExclusiveAnnotation] {
			if f.Changed {
				groups[g]++
			}
		}
	})
	fs.SortFlags = sorted
	if missing != nil {
		return Missing(cmd, args, fmt.Sprintf("Missing option %s.", optionHint(missing)))
	}
	var keys []string
	for g, n := range groups {
		if n > 1 {
			keys = append(keys, g)
		}
	}
	if len(keys) > 0 {
		sort.Strings(keys)
		names := strings.Fields(keys[0])
		for i, n := range names {
			names[i] = "--" + n
		}
		return Error(cmd, wordList(names)+" are mutually exclusive")
	}
	if err := cmd.ValidateFlagGroups(); err != nil {
		return Error(cmd, err.Error())
	}
	return nil
}

// wordList joins words as the Python CLI's format_list_of_words does:
// "a", "a and b", "a, b, and c".
func wordList(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	case 2:
		return words[0] + " and " + words[1]
	}
	return strings.Join(words[:len(words)-1], ", ") + ", and " + words[len(words)-1]
}

// sortedCopy returns a sorted copy of s.
func sortedCopy(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}
