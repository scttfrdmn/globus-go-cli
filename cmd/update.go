// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// releaseRepo is the GitHub repository whose releases `update` checks.
const releaseRepo = "scttfrdmn/globus-go-cli"

// githubAPIBase is the GitHub REST API root used by `update`. It is a variable
// so tests can point it at an httptest server.
var githubAPIBase = "https://api.github.com"

// executablePath returns the running binary's path with symlinks resolved, used
// to tell how the CLI was installed. It is a variable so tests can fake it.
var executablePath = func() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

// githubRelease is the subset of a GitHub release document `update` uses.
type githubRelease struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// getUpdateCommand returns the `update` command, the Go counterpart of the
// Python Globus CLI's `globus update`.
//
// Python upgrades itself with pip. The Go CLI ships as release binaries (and
// Homebrew/Scoop packages), so instead of replacing itself, `update` compares
// the running version with the newest GitHub release and prints how to
// upgrade. It never downloads or modifies anything, so it never prompts;
// --yes is accepted so scripts written for the Python CLI keep working.
func getUpdateCommand() *cobra.Command {
	var yes, force bool

	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update the Globus CLI to its latest version",
		Long: `Update the Globus CLI to its latest version.

The "globus update" command checks whether a more recent release of the Globus
CLI is available on GitHub (github.com/` + releaseRepo + `/releases) and, if
so, prints how to upgrade: the Homebrew or Scoop command when the CLI was
installed that way, otherwise the release download page.

Unlike the Python CLI, it does not modify the installed binary.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return runUpdate(ctx, cmd.OutOrStdout(), Version, force)
		},
	}

	cmd.Flags().BoolVar(&yes, "yes", false, `Automatically say "yes" to all prompts (accepted for compatibility; update never prompts)`)
	cmd.Flags().BoolVar(&force, "force", false, "show upgrade instructions even when up to date")
	_ = cmd.Flags().MarkHidden("force")

	return cmd
}

// runUpdate implements `update` for the given running version.
func runUpdate(ctx context.Context, out io.Writer, current string, force bool) error {
	latest, err := latestRelease(ctx)
	if err != nil {
		return fmt.Errorf("failed to lookup latest version, aborting: %w", err)
	}

	cur, curOK := parseCLIVersion(current)
	lat, latOK := parseCLIVersion(latest.TagName)
	switch {
	case curOK && latOK && cur.compare(lat) == 0 && !cur.local:
		fmt.Fprintf(out, "You are already running the latest version: %s\n", current)
		if !force {
			return nil
		}
		fmt.Fprintln(out, "continuing with update (--force)")
	case curOK && latOK && cur.compare(lat) >= 0:
		// A newer or local build (e.g. built from a commit after the tag).
		fmt.Fprintf(out, "You are running version %s, which is not older than the latest release (%s)\n", current, latest.TagName)
		if !force {
			return nil
		}
		fmt.Fprintln(out, "continuing with update (--force)")
	}

	fmt.Fprintf(out, "You are running version %s\nThe latest version is %s\n", current, latest.TagName)
	printUpgradeInstructions(out, latest)
	return nil
}

// latestRelease returns the newest published release of releaseRepo. It lists
// releases rather than using /releases/latest because that endpoint skips
// pre-releases, and this project publishes its builds as pre-releases.
func latestRelease(ctx context.Context) (*githubRelease, error) {
	url := strings.TrimRight(githubAPIBase, "/") + "/repos/" + releaseRepo + "/releases?per_page=30"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "globus-go-cli-update")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GitHub API returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var releases []githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("failed to decode GitHub releases: %w", err)
	}

	// Pick the highest version among published releases. Releases whose tag
	// does not parse are only used if nothing parses (newest first, as GitHub
	// orders them).
	var best, fallback *githubRelease
	var bestVer cliVersion
	for i := range releases {
		r := &releases[i]
		if r.Draft || r.TagName == "" {
			continue
		}
		if fallback == nil {
			fallback = r
		}
		if v, ok := parseCLIVersion(r.TagName); ok && (best == nil || v.compare(bestVer) > 0) {
			best, bestVer = r, v
		}
	}
	if best != nil {
		return best, nil
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, fmt.Errorf("no published releases found for %s", releaseRepo)
}

// printUpgradeInstructions tells the user how to install release r, based on
// how the running binary appears to have been installed.
func printUpgradeInstructions(out io.Writer, r *githubRelease) {
	exe, _ := executablePath()
	manager, upgrade := packageManager(exe)

	fmt.Fprintln(out, "The Globus CLI does not update itself.")
	if manager != "" && !r.Prerelease {
		fmt.Fprintf(out, "It was installed with %s; upgrade it with:\n  %s\n", manager, upgrade)
		return
	}
	if manager != "" {
		fmt.Fprintf(out, "It was installed with %s, which only receives full releases; %s is a pre-release.\n", manager, r.TagName)
	}
	fmt.Fprintf(out, "Download %s for your platform from:\n  %s\n", r.TagName, r.HTMLURL)
	if manager == "" && exe != "" {
		fmt.Fprintf(out, "and replace %s with the new binary.\n", exe)
	}
}

// packageManager reports the package manager that installed the binary at exe
// (judged from its path) and the command that upgrades it, or "" if none.
func packageManager(exe string) (name, upgrade string) {
	// Normalize Windows separators on every OS so the checks are portable.
	p := strings.ToLower(strings.ReplaceAll(exe, `\`, "/"))
	switch {
	case strings.Contains(p, "/cellar/") || strings.Contains(p, "/homebrew/") || strings.Contains(p, "/linuxbrew/"):
		return "Homebrew", "brew update && brew upgrade globus-go-cli"
	case strings.Contains(p, "/scoop/"):
		return "Scoop", "scoop update globus-go-cli"
	}
	return "", ""
}

// cliVersion is a parsed CLI version: MAJOR.MINOR.PATCH plus this project's
// "-N" release number (v4.10.0-1 tracks upstream 4.10.0, release 1).
type cliVersion struct {
	nums [4]int
	// local is set when the version carries anything after the release
	// number, e.g. `git describe` output (v4.10.0-1-3-gabc1234), -dirty, or
	// a goreleaser snapshot (-next): a build made after, or apart from, the
	// tagged release.
	local bool
}

var cliVersionRE = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-(\d+))?(.*)$`)

// parseCLIVersion parses v (with or without a leading "v"). It reports false
// for versions it cannot interpret, such as the "dev" placeholder.
func parseCLIVersion(v string) (cliVersion, bool) {
	m := cliVersionRE.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return cliVersion{}, false
	}
	var cv cliVersion
	for i := 0; i < 4; i++ {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return cliVersion{}, false
		}
		cv.nums[i] = n
	}
	cv.local = m[5] != ""
	return cv, true
}

// compare returns -1, 0, or 1 as v is older than, equal to, or newer than o,
// ignoring the local flag.
func (v cliVersion) compare(o cliVersion) int {
	for i := range v.nums {
		switch {
		case v.nums[i] < o.nums[i]:
			return -1
		case v.nums[i] > o.nums[i]:
			return 1
		}
	}
	return 0
}
