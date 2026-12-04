// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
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
