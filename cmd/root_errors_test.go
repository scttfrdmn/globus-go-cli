// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// runTree executes a root with one "fail" child (exactly one argument; its
// RunE errors) after wrapping RunE, and returns stdout+stderr.
func runTree(t *testing.T, args ...string) string {
	t.Helper()
	root := &cobra.Command{Use: "globus"}
	root.AddCommand(&cobra.Command{
		Use:  "fail ARG",
		Args: cobra.ExactArgs(1),
		RunE: func(*cobra.Command, []string) error { return errors.New("not logged in") },
	})
	wrapRunE(root)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	if err := root.Execute(); err == nil {
		t.Fatal("expected an error")
	}
	return out.String()
}

func TestRunErrorPrintsOnceWithoutUsage(t *testing.T) {
	got := runTree(t, "fail", "x")
	if n := strings.Count(got, "Error: not logged in"); n != 1 {
		t.Errorf("error printed %d times:\n%s", n, got)
	}
	if strings.Contains(got, "Usage:") {
		t.Errorf("runtime error should not print usage:\n%s", got)
	}
}

func TestUsageErrorStillPrintsUsage(t *testing.T) {
	got := runTree(t, "fail")
	if !strings.Contains(got, "Usage:") || !strings.Contains(got, "accepts 1 arg(s)") {
		t.Errorf("argument error should print usage:\n%s", got)
	}
}

func TestExitCodeFor(t *testing.T) {
	forbidden := &core.APIError{StatusCode: 403, Message: "session required"}
	for _, tc := range []struct {
		name string
		err  error
		spec string
		want int
	}{
		{"success", nil, "403=50", 0},
		{"error", errors.New("boom"), "", 1},
		{"mapped API error", fmt.Errorf("failed: %w", forbidden), "403=50", 50},
		{"unmapped API error", fmt.Errorf("failed: %w", forbidden), "404=50", 1},
		{"exit status", &output.ExitStatusError{Status: 4, Err: forbidden}, "", 4},
		// --map-http-status wins over the exit status, as in Python.
		{"mapped exit status", &output.ExitStatusError{Status: 4, Err: forbidden}, "403=50", 50},
		{"exit status without HTTP status", &output.ExitStatusError{Status: 4, Err: errors.New("login")}, "403=50", 4},
		{"invalid spec", &output.ExitStatusError{Status: 4, Err: forbidden}, "nonsense", 4},
	} {
		if got := exitCodeFor(tc.err, tc.spec); got != tc.want {
			t.Errorf("%s: exitCodeFor = %d, want %d", tc.name, got, tc.want)
		}
	}
}
