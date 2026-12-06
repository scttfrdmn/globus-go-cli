// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package usage

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// The expected values below are Python 3's difflib.get_close_matches and
// SequenceMatcher.ratio for the same inputs.

var lsOptions = []string{"--all", "--filter", "--help", "--local-user", "--long", "--orderby", "--recursive",
	"--config", "--format", "--jmespath", "--jq", "--map-http-status", "--profile", "--quiet", "--verbose"}

var apiCommands = []string{"auth", "compute", "flows", "gcs", "groups", "search", "timers", "timer", "transfer"}

func TestCloseMatches(t *testing.T) {
	long := strings.Repeat("a", 150) + strings.Repeat("b", 60) // autojunk applies from 200
	for _, tc := range []struct {
		word          string
		possibilities []string
		want          []string
	}{
		{"--foo", lsOptions, []string{"--format"}},
		{"--formt", lsOptions, []string{"--format"}},
		{"--lon", lsOptions, []string{"--long", "--config", "--all"}},
		{"--verbos", lsOptions, []string{"--verbose"}},
		{"--q", lsOptions, []string{"--jq", "--quiet"}},
		{"tranfer", apiCommands, []string{"transfer"}},
		{"group", apiCommands, []string{"groups"}},
		{"time", apiCommands, []string{"timer", "timers"}},
		{"serch", apiCommands, []string{"search"}},
		{"xyz", apiCommands, nil},
		// Equal ratios: the greater string first.
		{"ab", []string{"abc", "abd", "abe", "abf", "ab", "ba"}, []string{"ab", "abf", "abe"}},
		{"abcd", []string{"bcda", "dabc", "abdc", "acbd", "abcd"}, []string{"abcd", "dabc", "bcda"}},
		{long, []string{strings.Repeat("a", 140) + strings.Repeat("b", 70), strings.Repeat("a", 210), strings.Repeat("b", 210), strings.Repeat("ab", 105)},
			[]string{strings.Repeat("a", 210), strings.Repeat("a", 140) + strings.Repeat("b", 70)}},
		{"héllo", []string{"hello", "hallo", "héllo wörld"}, []string{"hello", "hallo", "héllo wörld"}},
	} {
		if got := closeMatches(tc.word, tc.possibilities); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("closeMatches(%.20q) = %q, want %q", tc.word, got, tc.want)
		}
	}
}

func TestRatio(t *testing.T) {
	long := strings.Repeat("a", 150) + strings.Repeat("b", 60)
	for _, tc := range []struct {
		a, b string
		want float64
	}{
		{"--format", "--foo", 0.6153846153846154},
		{"--all", "--lon", 0.6},
		{"timers", "time", 0.8},
		{"", "", 1},
		{"abc", "", 0},
		{strings.Repeat("a", 140) + strings.Repeat("b", 70), long, 0.6666666666666666},
		{strings.Repeat("a", 210), long, 0.7142857142857143},
		{strings.Repeat("ab", 105), long, 0.004761904761904762},
	} {
		if got := ratio([]rune(tc.a), []rune(tc.b)); math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("ratio(%.20q, %.20q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestDidYouMean(t *testing.T) {
	for _, tc := range []struct {
		matches []string
		want    string
	}{
		{nil, ""},
		{[]string{"--format"}, " Did you mean '--format'?"},
		// Sorted, as click's _format_possibilities sorts them.
		{[]string{"--long", "--config", "--all"}, " (Did you mean one of: '--all', '--config', '--long'?)"},
	} {
		if got := didYouMean(tc.matches); got != tc.want {
			t.Errorf("didYouMean(%q) = %q, want %q", tc.matches, got, tc.want)
		}
	}
}
