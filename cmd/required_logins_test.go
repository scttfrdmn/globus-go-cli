// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// TestRequiredLoginsNameCommands checks that every command in the table is
// one of the CLI's commands, with a RunE for wrapRunE to check it before.
func TestRequiredLoginsNameCommands(t *testing.T) {
	root := Execute()
	for path := range requiredLogins {
		c, _, err := root.Find(strings.Fields(path))
		if err != nil || commandPath(c) != path {
			t.Errorf("%q is not a command (found %q, %v)", path, commandPath(c), err)
			continue
		}
		if c.RunE == nil {
			t.Errorf("%q has no RunE", path)
		}
	}
}

// TestRequiredLoginsAreCheckedFirst runs a command the table lists, as
// ExitCode does, with logins missing and then present.
func TestRequiredLoginsAreCheckedFirst(t *testing.T) {
	// cobra runs initConfig, which creates ~/.globus-cli.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GLOBUS_PROFILE", "")
	viper.Set("format", "text")
	t.Cleanup(func() { viper.Set("format", "") })

	ran := false
	root := &cobra.Command{Use: "globus"}
	endpoint := &cobra.Command{Use: "endpoint"}
	permission := &cobra.Command{Use: "permission"}
	permission.AddCommand(&cobra.Command{Use: "list", RunE: func(*cobra.Command, []string) error {
		ran = true
		return nil
	}})
	endpoint.AddCommand(permission)
	root.AddCommand(endpoint)
	wrapRunE(root)
	execute := func() (string, int) {
		t.Helper()
		ran = false
		var out, errOut bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&errOut)
		root.SetArgs([]string{"endpoint", "permission", "list"})
		code := exitCodeFor(root.Execute(), "")
		if out.Len() != 0 {
			t.Errorf("stdout %q", out.String())
		}
		return errOut.String(), code
	}

	// No logins: both services are reported together, and the command
	// does not run.
	stderr, code := execute()
	if want := "MissingLoginError: Missing logins for Globus Auth and Globus Transfer.\nPlease run:\n\n  globus login\n\n"; stderr != want || code != 4 || ran {
		t.Errorf("no logins: exit %d, ran %v, stderr\n got  %q\n want %q", code, ran, stderr, want)
	}

	// A token without every login scope is no login.
	profile := viper.GetString("profile")
	transferScope, _ := globusauth.Scope(globusauth.ServiceTransfer)
	authScope, _ := globusauth.Scope(globusauth.ServiceAuth)
	if err := globusauth.StoreTokens(profile, time.Now(),
		globusauth.StoredToken{ResourceServer: "transfer.api.globus.org", AccessToken: "at", Scope: transferScope, ExpiresIn: 3600},
		globusauth.StoredToken{ResourceServer: "auth.globus.org", AccessToken: "at", Scope: "openid profile email", ExpiresIn: 3600},
	); err != nil {
		t.Fatal(err)
	}
	stderr, code = execute()
	if want := "MissingLoginError: Missing login for Globus Auth.\nPlease run:\n\n  globus login\n\n"; stderr != want || code != 4 || ran {
		t.Errorf("missing scope: exit %d, ran %v, stderr\n got  %q\n want %q", code, ran, stderr, want)
	}

	// Every login: the command runs.
	if err := globusauth.StoreTokens(profile, time.Now(),
		globusauth.StoredToken{ResourceServer: "auth.globus.org", AccessToken: "at", Scope: authScope, ExpiresIn: 3600},
	); err != nil {
		t.Fatal(err)
	}
	if stderr, code = execute(); stderr != "" || code != 0 || !ran {
		t.Errorf("logged in: exit %d, ran %v, stderr %q", code, ran, stderr)
	}
}

// TestTimerCommandsAcceptGrantedTimersToken checks that the login check of
// a timer command (#127) takes a Timers token as Globus Auth grants Python's
// Timers scope: with the scope string, without its Transfer dependency.
func TestTimerCommandsAcceptGrantedTimersToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GLOBUS_PROFILE", "")

	ran := false
	root := &cobra.Command{Use: "globus"}
	timer := &cobra.Command{Use: "timer"}
	timer.AddCommand(&cobra.Command{Use: "list", RunE: func(*cobra.Command, []string) error {
		ran = true
		return nil
	}})
	root.AddCommand(timer)
	wrapRunE(root)
	execute := func() (string, int) {
		t.Helper()
		ran = false
		var errOut bytes.Buffer
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&errOut)
		root.SetArgs([]string{"timer", "list"})
		code := exitCodeFor(root.Execute(), "")
		return errOut.String(), code
	}

	// As in Python, the login to run is a plain one.
	stderr, code := execute()
	if want := "MissingLoginError: Missing login for Globus Timers.\nPlease run:\n\n  globus login\n\n"; stderr != want || code != 4 || ran {
		t.Errorf("no login: exit %d, ran %v, stderr\n got  %q\n want %q", code, ran, stderr, want)
	}

	rs, _ := globusauth.ResourceServer(globusauth.ServiceTimers)
	if err := globusauth.StoreTokens(viper.GetString("profile"), time.Now(), globusauth.StoredToken{ResourceServer: rs,
		AccessToken: "at", Scope: "https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer", ExpiresIn: 3600}); err != nil {
		t.Fatal(err)
	}
	if stderr, code = execute(); stderr != "" || code != 0 || !ran {
		t.Errorf("logged in: exit %d, ran %v, stderr %q", code, ran, stderr)
	}
}
