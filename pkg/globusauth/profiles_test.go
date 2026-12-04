// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package globusauth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProfilesListsOnlyProfilesWithTokens(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows

	if got, err := Profiles(); err != nil || len(got) != 0 {
		t.Fatalf("Profiles() with no tokens dir = %v, %v; want none", got, err)
	}

	tok := StoredToken{ResourceServer: "transfer.api.globus.org", AccessToken: "AgTransferToken", Scope: "urn:globus:auth:scope:transfer.api.globus.org:all", ExpiresIn: 172800, TokenType: "Bearer"}
	for _, p := range []string{"work", "default"} {
		if err := StoreTokens(p, time.Now(), tok); err != nil {
			t.Fatal(err)
		}
	}
	// Opening a profile's store creates an empty token file; it must not count.
	if _, err := Store("typo"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".globus-cli", "tokens")
	for name, content := range map[string]string{
		"corrupt.json":      "{not json",
		"default.json.tmp":  "{}",
		"notes.txt":         "x",
		"unrelated-dir.bak": "",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Profiles()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "default,work" {
		t.Errorf("Profiles() = %v, want [default work]", got)
	}
}
