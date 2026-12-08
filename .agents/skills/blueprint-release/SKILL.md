---
name: blueprint-release
description: Publish and verify a versioned Blueprint application release on GitHub Releases. Use when the user invokes $blueprint-release or asks to release, publish, tag, or ship a Blueprint SemVer version or release candidate; owns tag validation, annotated tag publication, GitHub Actions monitoring, and public archive verification.
---

# Blueprint Release

## Contract

Work only in the Blueprint repository. Publish only the application GitHub Release (GoReleaser static binaries plus `checksums.txt`). Never update Homebrew from this workflow, deploy to Cloudflare, create a release-preparation PR, or edit tracked version or changelog files.

A request naming a concrete version and asking to release or publish it authorizes the complete workflow: verify live `origin/main` state and green CI, create and push the annotated tag on `origin/main`, monitor GitHub Actions, and verify the published GitHub Release archives. Do not ask for another confirmation.

Keep preparation, readiness, explanation, or validation requests read-only. Require `vX.Y.Z`, `vX.Y.Z-alpha.N`, `vX.Y.Z-beta.N`, or `vX.Y.Z-rc.N` before publishing.
Use nonnegative integers without leading zeros for `X`, `Y`, and `Z`. Start `N` at 1 without leading zeros.
Use alpha for incomplete features, beta for feature-complete testing, and rc when all release gates pass.
Increment the candidate number for each publication. For fixes after a stable release, increment PATCH instead of appending a suffix.
For an accepted candidate, promote its tested commit unchanged to the final tag.

Stop rather than stash, reset, discard, stage, or commit unrelated user changes. Never delete, replace, or force-move a release tag. Never push commits directly to `main`.

## Inspect Live State

Read `internal/version/version.go`, `.goreleaser.yaml`, `.github/workflows/ci.yml`, and `.github/workflows/release.yml` before acting.
Git tags are the single source of truth for release versions. GoReleaser injects `internal/version.Version` via `-ldflags -X`, and source or `go install` builds fall back to `runtime/debug.ReadBuildInfo()`. GoReleaser generates release notes directly from Conventional Commits relative to the previous stable tag.

Set `TAG` to the requested `v...` value and `VERSION` to the value without `v`.

Check the live state before tagging:

```bash
git status --short --branch
git fetch origin --tags --prune
gh auth status
gh release list --repo samzong/blueprint --limit 10
git tag --sort=-version:refname | head -20
git ls-remote --tags origin "refs/tags/$TAG"
uv run --no-project python ~/.agents/skills/repo-baseline/scripts/version_audit.py .
```

Require all of these before tagging:

- `origin/main` SHA is resolved and its `CI` workflow run succeeded
- the requested tag does not exist locally, remotely, or as a GitHub Release
- the requested version has higher SemVer precedence than every published `v*` tag
- at least one release-note Conventional Commit (`feat`, `fix`, `perf`, `refactor`, `docs`, or breaking `!`) exists between the previous stable tag and `origin/main`

Review the release delta with `git log` and `git diff --stat` from the previous stable tag to `origin/main`. Do not infer current release state from memory.
Compare candidate numbers numerically. If a target used undotted prereleases such as `beta1`, start dotted prereleases with the next target version.
If the workflow and this skill disagree, stop before publication and report the conflict.

## Tag and Publish

1. Resolve `MAIN_SHA="$(git rev-parse origin/main)"` and confirm `CI` succeeded on that exact SHA (`gh run list -R samzong/blueprint --workflow=ci.yml --commit "$MAIN_SHA"`).
2. Confirm `TAG` is still absent locally and on `origin`.
3. Create and push only the annotated tag:

```bash
git tag -a "$TAG" "$MAIN_SHA" -m "$TAG"
git push origin "refs/tags/$TAG"
```

4. Read back the remote peeled tag commit (`git ls-remote --tags origin "refs/tags/${TAG}^{}"`) and require it to equal `$MAIN_SHA`.

The tag-triggered `Release` workflow owns GitHub Release creation via GoReleaser. Do not create a GitHub Release manually. Wait for the run whose tag and commit SHA match `$TAG`, and require both `verify` and `release` jobs to succeed.

If `release` fails due to a transient infrastructure error, rerun the failed job once or trigger `workflow_dispatch` with input `tag=$TAG`. Never delete, force-move, or reuse a published tag.

Homebrew updates for stable releases are owned separately by `samzong/homebrew-tap` (`packages/manifest.yml` scanner).

## Verify Published Artifacts

1. Use `gh release view "$TAG" --repo samzong/blueprint` and `gh release list --repo samzong/blueprint --limit 5` to verify:
   - `isDraft=false`
   - for a prerelease: `isPrerelease=true`, `isLatest=false`, and GitHub's `Latest` release did not change
   - for a stable release: `isPrerelease=false`
   - non-empty release notes generated from Conventional Commits
   - all six platform archives (`blueprint-v$VERSION-{darwin,linux}-{amd64,arm64}.tar.gz`, `blueprint-v$VERSION-windows-{amd64,arm64}.zip`) plus `checksums.txt` are attached
2. Download the host platform archive and `checksums.txt` into a disposable scratch directory, verify its SHA-256 digest against `checksums.txt`, extract `blueprint`, and require `blueprint --version` to print `blueprint $VERSION`.
3. Remove all disposable scratch files after verification.

## Report

Report the released version, tagged commit SHA, annotated tag, `CI` URL, `Release` workflow URL, GitHub Release URL, verified archive SHA-256, and extracted-binary `--version` output.

Claim completion only after the GitHub Release and downloaded binary pass verification.
