// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/scttfrdmn/globus-go-cli/cmd"
)

// TestReferenceUpToDate fails when docs/reference no longer matches the
// commands. Run `make docs` to regenerate it.
func TestReferenceUpToDate(t *testing.T) {
	out, err := generate(cmd.Execute())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range out {
		got, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference", name))
		if err != nil {
			t.Errorf("%s: %v (run `make docs`)", name, err)
			continue
		}
		// A Windows checkout may have CRLF line endings.
		got = bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n"))
		if !bytes.Equal(got, want) {
			t.Errorf("docs/reference/%s is out of date; run `make docs`", name)
		}
	}
}
