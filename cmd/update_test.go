// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package cmd

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// releasesFixture mirrors GET /repos/scttfrdmn/globus-go-cli/releases: newest
// first, recent builds published as pre-releases, a stale "Latest" full
// release, and a draft that must be ignored.
const releasesFixture = `[
  {"tag_name": "v4.11.0-1", "html_url": "https://github.com/scttfrdmn/globus-go-cli/releases/tag/v4.11.0-1", "draft": true, "prerelease": false},
  {"tag_name": "v4.10.0-1", "html_url": "https://github.com/scttfrdmn/globus-go-cli/releases/tag/v4.10.0-1", "draft": false, "prerelease": true},
  {"tag_name": "v4.8.1-8", "html_url": "https://github.com/scttfrdmn/globus-go-cli/releases/tag/v4.8.1-8", "draft": false, "prerelease": true},
  {"tag_name": "v4.8.1-10", "html_url": "https://github.com/scttfrdmn/globus-go-cli/releases/tag/v4.8.1-10", "draft": false, "prerelease": true},
  {"tag_name": "v3.37.0-1", "html_url": "https://github.com/scttfrdmn/globus-go-cli/releases/tag/v3.37.0-1", "draft": false, "prerelease": false}
]`

// useMockGitHub points githubAPIBase at a server returning body for the
// releases listing and fakes the executable path.
func useMockGitHub(t *testing.T, status int, body, exe string) *[]*http.Request {
	t.Helper()
	var seen []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		if r.URL.Path != "/repos/scttfrdmn/globus-go-cli/releases" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	origBase, origExe := githubAPIBase, executablePath
	githubAPIBase = srv.URL
	executablePath = func() (string, error) { return exe, nil }
	t.Cleanup(func() { githubAPIBase, executablePath = origBase, origExe })
	return &seen
}

// runUpdateCmd runs `update ARGS...` as version and returns stdout.
func runUpdateCmd(t *testing.T, version string, args ...string) (string, error) {
	t.Helper()
	orig := Version
	Version = version
	t.Cleanup(func() { Version = orig })
	cmd := getUpdateCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestUpdateReportsNewerPrerelease(t *testing.T) {
	seen := useMockGitHub(t, http.StatusOK, releasesFixture, "/usr/local/bin/globus")
	out, err := runUpdateCmd(t, "4.8.1-8", "--yes")
	if err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 1 {
		t.Fatalf("expected 1 GitHub request, got %d", len(*seen))
	}
	req := (*seen)[0]
	if req.Method != http.MethodGet || req.URL.Query().Get("per_page") != "30" ||
		req.Header.Get("Accept") != "application/vnd.github+json" || req.Header.Get("User-Agent") == "" {
		t.Errorf("unexpected request %s %s headers=%v", req.Method, req.URL, req.Header)
	}
	for _, want := range []string{
		"You are running version 4.8.1-8\nThe latest version is v4.10.0-1\n",
		"does not update itself",
		"https://github.com/scttfrdmn/globus-go-cli/releases/tag/v4.10.0-1",
		"replace /usr/local/bin/globus",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "v4.11.0-1") {
		t.Errorf("draft release must be ignored:\n%s", out)
	}
}

func TestUpdateAlreadyLatest(t *testing.T) {
	useMockGitHub(t, http.StatusOK, releasesFixture, "/usr/local/bin/globus")
	out, err := runUpdateCmd(t, "v4.10.0-1")
	if err != nil {
		t.Fatal(err)
	}
	if out != "You are already running the latest version: v4.10.0-1\n" {
		t.Errorf("unexpected output:\n%s", out)
	}

	// The hidden --force flag continues to the instructions, as in Python.
	out, err = runUpdateCmd(t, "4.10.0-1", "--force")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "continuing with update (--force)") || !strings.Contains(out, "releases/tag/v4.10.0-1") {
		t.Errorf("unexpected --force output:\n%s", out)
	}
}

func TestUpdateLocalBuildAfterLatest(t *testing.T) {
	useMockGitHub(t, http.StatusOK, releasesFixture, "/usr/local/bin/globus")
	for _, v := range []string{"v4.10.0-1-3-gf58ca7d", "v4.10.0-1-dirty", "4.10.1-next", "v4.11.0-1"} {
		out, err := runUpdateCmd(t, v)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "not older than the latest release (v4.10.0-1)") || strings.Contains(out, "does not update itself") {
			t.Errorf("%s: unexpected output:\n%s", v, out)
		}
	}
}

func TestUpdateDevBuildShowsLatest(t *testing.T) {
	useMockGitHub(t, http.StatusOK, releasesFixture, "/usr/local/bin/globus")
	out, err := runUpdateCmd(t, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "You are running version dev\nThe latest version is v4.10.0-1\n") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestUpdatePackageManagerInstructions(t *testing.T) {
	full := `[{"tag_name": "v4.12.0-1", "html_url": "https://github.com/scttfrdmn/globus-go-cli/releases/tag/v4.12.0-1", "prerelease": false}]`

	useMockGitHub(t, http.StatusOK, full, "/opt/homebrew/Cellar/globus-go-cli/4.10.0-1/bin/globus")
	out, err := runUpdateCmd(t, "4.10.0-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "installed with Homebrew") || !strings.Contains(out, "brew update && brew upgrade globus-go-cli") {
		t.Errorf("Homebrew output:\n%s", out)
	}

	useMockGitHub(t, http.StatusOK, full, `C:\Users\me\scoop\apps\globus-go-cli\current\globus.exe`)
	out, err = runUpdateCmd(t, "4.10.0-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "scoop update globus-go-cli") {
		t.Errorf("Scoop output:\n%s", out)
	}

	// Package managers only get full releases; a pre-release needs a download.
	useMockGitHub(t, http.StatusOK, releasesFixture, "/opt/homebrew/Cellar/globus-go-cli/4.8.1-8/bin/globus")
	out, err = runUpdateCmd(t, "4.8.1-8")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "v4.10.0-1 is a pre-release") || !strings.Contains(out, "releases/tag/v4.10.0-1") ||
		strings.Contains(out, "brew upgrade") || strings.Contains(out, "replace ") {
		t.Errorf("Homebrew pre-release output:\n%s", out)
	}
}

func TestUpdateLookupFailure(t *testing.T) {
	useMockGitHub(t, http.StatusForbidden, `{"message": "API rate limit exceeded"}`, "/usr/local/bin/globus")
	_, err := runUpdateCmd(t, "4.8.1-8")
	if err == nil || !strings.Contains(err.Error(), "failed to lookup latest version") || !strings.Contains(err.Error(), "rate limit") {
		t.Errorf("expected a lookup error, got %v", err)
	}
}

func TestParseCLIVersion(t *testing.T) {
	cases := []struct {
		in    string
		nums  [4]int
		local bool
		ok    bool
	}{
		{"v4.10.0-1", [4]int{4, 10, 0, 1}, false, true},
		{"4.10.0-1", [4]int{4, 10, 0, 1}, false, true},
		{"v3.37.0", [4]int{3, 37, 0, 0}, false, true},
		{"v4.10.0-1-3-gf58ca7d", [4]int{4, 10, 0, 1}, true, true},
		{"v4.10.0-1-dirty", [4]int{4, 10, 0, 1}, true, true},
		{"4.10.1-next", [4]int{4, 10, 1, 0}, true, true},
		{"dev", [4]int{}, false, false},
		{"f58ca7d", [4]int{}, false, false},
	}
	for _, c := range cases {
		v, ok := parseCLIVersion(c.in)
		if ok != c.ok || v.nums != c.nums || v.local != c.local {
			t.Errorf("parseCLIVersion(%q) = %+v, %v; want %v local=%v ok=%v", c.in, v, ok, c.nums, c.local, c.ok)
		}
	}
	a, _ := parseCLIVersion("v4.8.1-10")
	b, _ := parseCLIVersion("v4.8.1-8")
	if a.compare(b) != 1 || b.compare(a) != -1 || a.compare(a) != 0 {
		t.Error("release numbers must compare numerically (4.8.1-10 > 4.8.1-8)")
	}
}
