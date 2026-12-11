// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package flows

import (
	"fmt"
	"os"
	"testing"
)

// TestMain runs the package's tests with HOME (and USERPROFILE, which
// os.UserHomeDir reads on Windows) set to a new temporary directory, so a
// test that reaches the CLI's token storage finds the empty storage of a
// user who is not logged in, never the storage under the real
// ~/.globus-cli. It is set once, before any test runs.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "globus-flows-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(name, home); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
