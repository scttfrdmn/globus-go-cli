// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// runTree executes a root with one "fail" child (exactly one argument; its
// RunE errors) after preparing it as ExitCode does, and returns
// stdout+stderr.
func runTree(t *testing.T, args ...string) string {
	t.Helper()
	// cobra runs initConfig, which creates ~/.globus-cli.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COLUMNS", "80")
	root := &cobra.Command{Use: "globus"}
	root.AddCommand(&cobra.Command{
		Use:  "fail ARG",
		Args: cobra.ExactArgs(1),
		RunE: func(*cobra.Command, []string) error { return errors.New("not logged in") },
	})
	prepare(root)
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

// TestUsageErrorPrintsClickUsage checks that an argument error prints
// click's usage line and error, once, without cobra's usage block (see
// TestUsageErrors for the CLI's commands).
func TestUsageErrorPrintsClickUsage(t *testing.T) {
	if got, want := runTree(t, "fail", "a", "b"), "Usage: globus fail [OPTIONS] ARG\n\nError: Got unexpected extra argument (b)\n"; got != want {
		t.Errorf("output\n got  %q\n want %q", got, want)
	}
	if got := runTree(t, "fail"); !strings.HasPrefix(got, "Missing argument 'ARG'.\n\nUsage:\n  globus fail ARG [flags]\n") {
		t.Errorf("run with nothing, a missing argument should print the help:\n%s", got)
	}
}

// sdkAPIError returns the error the SDK builds (core.NewAPIError) for a
// JSON error response with status and body to a GET of rawURL.
func sdkAPIError(t *testing.T, rawURL string, status int, body string) error {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Request: req}
	return fmt.Errorf("failed to do it: %w", core.NewAPIError(resp, body))
}

// TestRunErrorsGoThroughTheHooks runs failing commands as ExitCode does
// (wrapRunE, then exitCodeFor) and checks what they print and exit with.
func TestRunErrorsGoThroughTheHooks(t *testing.T) {
	// cobra runs initConfig, which creates ~/.globus-cli.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	viper.Set("format", "text")
	t.Cleanup(func() { viper.Set("format", "") })
	session := sdkAPIError(t, "https://transfer.api.globus.org/v0.10/endpoint/abc", http.StatusForbidden,
		`{"code": "AuthorizationRequired", "message": "m", "authorization_parameters": {"session_required_policies": ["p1"]}}`)
	transferErr := sdkAPIError(t, "https://transfer.api.globus.org/v0.10/transfer", http.StatusBadRequest,
		`{"code": "ClientError.BadRequest.NoTransferItems", "message": "A transfer requires at least one item", "request_id": "oUAA6Sq2P"}`)
	login := errhooks.NewMissingLoginError("Missing login for Globus Transfer.", "globus login")
	for _, tc := range []struct {
		name           string
		err            error
		spec           string
		stdout, stderr string
		code           int
	}{
		{"session requirement", session, "",
			errhooks.DefaultSessionReauthMessage + "\n\nPlease run:\n\n    globus session update --policy 'p1'\n\nto re-authenticate with the required identities.\n", "", 4},
		{"session requirement, mapped", session, "403=50", "", "", 50},
		{"Transfer error", transferErr, "",
			"", "Globus CLI Error: A Transfer API Error Occurred.\nHTTP status:      400\nrequest_id:       oUAA6Sq2P\n" +
				"code:             ClientError.BadRequest.NoTransferItems\nmessage:          A transfer requires at least one item\n", 1},
		{"Transfer error, mapped", transferErr, "400=51", "", "", 51},
		// MissingLoginError is not an API error: no HTTP status to map.
		{"missing login", login, "403=50", "", "MissingLoginError: Missing login for Globus Transfer.\nPlease run:\n\n  globus login\n\n", 4},
		{"other errors", errors.New("boom"), "", "", "Error: boom\n", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &cobra.Command{Use: "globus"}
			root.AddCommand(&cobra.Command{Use: "fail", RunE: func(*cobra.Command, []string) error { return tc.err }})
			wrapRunE(root)
			var out, errOut bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&errOut)
			root.SetArgs([]string{"fail"})
			code := exitCodeFor(root.Execute(), tc.spec)
			if code != tc.code {
				t.Errorf("exit code %d, want %d", code, tc.code)
			}
			if tc.spec != "" {
				return // the output is the same as unmapped
			}
			if out.String() != tc.stdout || errOut.String() != tc.stderr {
				t.Errorf("stdout:\n got  %q\n want %q\nstderr:\n got  %q\n want %q", out.String(), tc.stdout, errOut.String(), tc.stderr)
			}
		})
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
