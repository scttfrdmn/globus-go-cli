// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package main

import (
	"os"

	"github.com/scttfrdmn/globus-go-cli/cmd"
)

func main() {
	// Cobra prints the error (once); ExitCode only maps it to a status.
	code, _ := cmd.ExitCode()
	os.Exit(code)
}
