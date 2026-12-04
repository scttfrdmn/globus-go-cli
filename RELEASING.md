<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors -->

# Releasing

Releases are built by [GoReleaser](https://goreleaser.com/) from a pushed
`v*` tag (`.github/workflows/release.yml`, config in `.goreleaser.yaml`).

## Version numbers

`MAJOR.MINOR.PATCH-N`: `MAJOR.MINOR.PATCH` is the Python globus-sdk version
the pinned Go SDK ports (e.g. `4.10.0` for globus-go-sdk `v4.10.0-3`), and
`N` is this project's release number for that SDK version, starting at 1.
Every `-N` tag is a semver pre-release, so GitHub marks it as one and
GoReleaser skips the Homebrew and Scoop uploads (`skip_upload: auto`).

## Steps

1. Make sure `main` is green and the milestone's issues are closed or moved.
2. Open a PR that moves the `## [Unreleased]` entries in `CHANGELOG.md`
   under `## [X.Y.Z-N] - YYYY-MM-DD`. Merge it once CI passes.
3. Tag the merge commit and push the tag:

   ```bash
   git checkout main && git pull
   git tag -a vX.Y.Z-N -m "Release vX.Y.Z-N"
   git push origin vX.Y.Z-N
   ```

4. Watch the "Release with GoReleaser" workflow. It publishes binaries for
   macOS, Linux and Windows plus `checksums.txt`. The Docker image is pushed
   only when the `DOCKER_USERNAME` and `DOCKER_TOKEN` secrets are set.
5. Check the release: download one archive, verify it against
   `checksums.txt`, and confirm that `globus version` prints the new version.
6. Close the milestone.

## Fixing a bad tag

If the workflow failed before publishing, delete the tag and re-tag the
fixed commit:

```bash
git tag -d vX.Y.Z-N
git push origin :refs/tags/vX.Y.Z-N
```

If a release was already published, don't reuse its version. Cut `-N+1`.
