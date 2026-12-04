// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// runCLIProfileList runs `cli-profile-list ARGS...` with HOME at a temp dir
// holding token files for the given profiles, as the given current profile.
func runCLIProfileList(t *testing.T, current string, profiles []string, args ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	tok := globusauth.StoredToken{
		ResourceServer: "auth.globus.org",
		AccessToken:    "AgAuthAccessToken",
		RefreshToken:   "AgAuthRefreshToken",
		Scope:          "openid profile email urn:globus:auth:scope:auth.globus.org:view_identities",
		ExpiresIn:      172800,
		TokenType:      "Bearer",
	}
	for _, p := range profiles {
		if err := globusauth.StoreTokens(p, time.Now(), tok); err != nil {
			t.Fatal(err)
		}
	}

	orig := viper.GetString("profile")
	viper.Set("profile", current)
	t.Cleanup(func() { viper.Set("profile", orig) })

	cmd := getCLIProfileListCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestCLIProfileListMatchesPythonTable(t *testing.T) {
	out := runCLIProfileList(t, "default", []string{"work", "default"})
	want := "" +
		"    | GLOBUS_PROFILE | is_default\n" +
		"----+----------------+-----------\n" +
		"->  | default        | True      \n" +
		"    | work           | False     \n"
	if out != want {
		t.Errorf("output:\n%q\nwant:\n%q", out, want)
	}
}

func TestCLIProfileListMarksCurrentProfileAndAll(t *testing.T) {
	out := runCLIProfileList(t, "work", []string{"default", "work"}, "--all")
	want := "" +
		"    | GLOBUS_PROFILE | is_default | GLOBUS_SDK_ENVIRONMENT\n" +
		"----+----------------+------------+-----------------------\n" +
		"    | default        | True       | production            \n" +
		"->  | work           | False      | production            \n"
	if out != want {
		t.Errorf("output:\n%q\nwant:\n%q", out, want)
	}
}

func TestCLIProfileListEmpty(t *testing.T) {
	if out := runCLIProfileList(t, "default", nil); out != "" {
		t.Errorf("expected no output without stored profiles, got %q", out)
	}
}
