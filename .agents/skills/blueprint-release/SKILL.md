---
name: blueprint-release
description: Publish and verify a versioned Blueprint application release on GitHub and npm. Use when the user invokes $blueprint-release or asks to release, publish, tag, or ship a Blueprint SemVer version or release candidate; owns the release preparation PR, annotated tag, GitHub Actions monitoring, and public artifact verification.
---

# Blueprint Release

## Contract

Work only in the Blueprint repository. Publish only the application GitHub Release (GoReleaser static binaries plus `checksums.txt`) and the `@samzong/blueprint` npm launcher package. Never update Homebrew, deploy to Cloudflare, or modify unrelated files.

A request naming a concrete version and asking to release or publish it authorizes the complete workflow: create the release preparation PR on `chore/release-<tag>` via `gmc wt`, land it into `main` after green CI and independent review, create and push the annotated tag on `origin/main`, monitor GitHub Actions, and verify both published artifacts. Do not ask for another confirmation.

Keep preparation, readiness, explanation, or validation requests read-only. Require `vX.Y.Z`, `vX.Y.Z-alpha.N`, `vX.Y.Z-beta.N`, or `vX.Y.Z-rc.N` before publishing.
Use nonnegative integers without leading zeros for `X`, `Y`, and `Z`. Start `N` at 1 without leading zeros.
Use alpha for incomplete features, beta for feature-complete testing, and rc when all release gates pass.
Increment the candidate number for each publication. For fixes after a stable release, increment PATCH instead of appending a suffix.
For an accepted candidate, promote its tested content unchanged. Change only required version metadata during promotion.

Stop rather than stash, reset, discard, stage, or commit unrelated user changes. Never delete, replace, or force-move a release tag. Never push commits directly to `main`.

## Inspect Live State

Read `internal/version/version.go`, `npm/package.json`, `.goreleaser.yaml`, `cliff.toml`, `CHANGELOG.md`, `.github/workflows/ci.yml`, and `.github/workflows/release.yml` before acting.
Use `internal/version/version.go` and `npm/package.json` together as synchronized version sources for the release tag. The first workflow job (`verify`) must reject invalid tags, mismatched manifest versions, and empty changelog notes before building or publishing.

Set `TAG` to the requested `v...` value and `VERSION` to the value without `v`.
Set `NPM_TAG` to `alpha`, `beta`, or `rc` for a prerelease. For a stable release, set `NPM_TAG=latest`.

Check the live state before editing:

```bash
git status --short --branch
git fetch origin --tags --prune
gh auth status
gh release list --repo samzong/blueprint --limit 10
git tag --sort=-version:refname | head -20
git ls-remote --tags origin "refs/tags/$TAG"
npm view @samzong/blueprint version
npm view @samzong/blueprint dist-tags --json
npm view @samzong/blueprint versions --json
npm view "@samzong/blueprint@$VERSION" version
uv run --no-project python ~/.agents/skills/repo-baseline/scripts/version_audit.py .
```

Require all of these before editing:

- the requested tag does not exist locally, remotely, or as a GitHub Release
- the requested version returns `E404` from npm
- the requested version has higher SemVer precedence than every published version in its release line
- commits exist after the latest published release

Review the release delta with `git log` and `git diff --stat` from the latest published tag to `origin/main`. Do not infer current release state from memory.
Compare candidate numbers numerically. If a target used undotted prereleases such as `beta1`, start dotted prereleases with the next target version.
If the workflow and this skill disagree, stop before publication and report the conflict.

## Prepare the Release PR

Create a clean worktree `chore/release-$TAG` from current `origin/main` using `gmc wt add chore/release-$TAG -b origin/main`.

1. Set `var Version = "$VERSION"` in `internal/version/version.go`.
2. Set `"version": "$VERSION"` in `npm/package.json`.
3. Update `CHANGELOG.md` from Conventional Commits with `git-cliff --config cliff.toml --tag "$TAG"` so the `## [$VERSION] (YYYY-MM-DD)` section contains at least one `* ` change entry. Review the generated English notes before publication.
4. Run all local checks and smoke-test the Go binary and npm launcher in a disposable scratch directory:

```bash
go vet ./...
go test -race -count=1 ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$SCRATCH/blueprint" ./cmd/blueprint
"$SCRATCH/blueprint" --version
node --test ./npm/test/launcher.test.mjs
npm pack ./npm --pack-destination "$SCRATCH"
BLUEPRINT_BINARY_PATH="$SCRATCH/blueprint" npm install --global --prefix "$SCRATCH/prefix" "$SCRATCH/samzong-blueprint-$VERSION.tgz"
BLUEPRINT_BINARY_PATH="$SCRATCH/blueprint" "$SCRATCH/prefix/bin/blueprint" --version
uv run --no-project python ~/.agents/skills/repo-baseline/scripts/version_audit.py .
```

Require both `blueprint --version` outputs to print `blueprint $VERSION`, `git diff --check` to pass, and non-localization CJK checks to return zero matches.

Commit with sign-off (`chore(release): prepare $TAG`), publish the draft PR through `ship`, wait for green CI and independent review, and squash-merge into `main` through `land`. Never tag an unmerged preparation branch.

## Tag and Publish

After the preparation PR merges into `main`:

1. Fetch `origin` with tags (`git fetch origin --tags --prune`) and resolve the exact `origin/main` SHA.
2. Wait for the `CI` workflow on that exact `origin/main` SHA to succeed.
3. Confirm `internal/version/version.go`, `npm/package.json`, and `CHANGELOG.md` match `$VERSION` at that SHA, and confirm `$TAG` still does not exist locally or remotely.
4. Create and push only the annotated tag:

```bash
git tag -a "$TAG" "$MAIN_SHA" -m "$TAG"
git push origin "refs/tags/$TAG"
```

The tag-triggered `Release` workflow owns GitHub Release creation (via GoReleaser) and npm publication (via npm OIDC Trusted Publishing with `id-token: write`). Do not create either publication separately. Wait for the run whose tag and commit SHA match `$TAG`, and require `verify`, `release`, and `publish-npm` to succeed.

If a job fails, inspect its exact failed log. Rerun failed jobs once only when evidence shows a transient infrastructure failure. Otherwise stop and report the blocker.

## Verify Published Artifacts

1. Use `gh release view "$TAG" --repo samzong/blueprint` to require a non-draft release.
   - For a prerelease, require `isPrerelease=true`, `isLatest=false`, and confirm GitHub's latest release did not change.
   - For a stable release, require `isPrerelease=false`.
   - Confirm the release notes match the `## [$VERSION]` section in `CHANGELOG.md`.
   - Confirm all six platform archives (`blueprint-v$VERSION-{darwin,linux}-{amd64,arm64}.tar.gz`, `blueprint-v$VERSION-windows-{amd64,arm64}.zip`) and `checksums.txt` are attached.
2. Download the host platform archive and `checksums.txt` into a disposable scratch directory, verify its SHA-256 digest against `checksums.txt`, extract `blueprint`, and require `blueprint --version` to print `blueprint $VERSION`.
3. Inspect npm:
   - Require `npm view "@samzong/blueprint@$VERSION"` to report `$VERSION`, `dist.integrity`, and `dist.tarball`.
   - Require `npm view @samzong/blueprint dist-tags --json` to map `$NPM_TAG` to `$VERSION`.
   - For a prerelease, require npm `latest` to remain unchanged.
4. Install `@samzong/blueprint@$VERSION` from npm under a disposable scratch prefix (without `BLUEPRINT_BINARY_PATH`) so `postinstall` downloads and verifies the GitHub Release archive, and require its `blueprint --version` to print `blueprint $VERSION`.
5. Remove all disposable scratch files after verification.

If GitHub publication succeeds but npm publication fails, use the existing `workflow_dispatch` input `tag` after diagnosing the failure. Do not recreate the tag or GitHub Release. Do not retry an npm version that already exists.

## Report

Report the released version, preparation PR URL, release commit SHA, annotated tag, CI URL, Release workflow URL, GitHub Release URL, npm package URL, npm dist-tags and integrity, verified archive SHA-256, and installed-binary version checks.

Claim completion only after both GitHub Release and npm artifacts are verified.
