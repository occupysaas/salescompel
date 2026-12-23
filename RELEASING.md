# Releasing SalesCompel

Before the first release, `0.1.0`, someone other than the docs' author must
follow the quickstart on a clean machine
([G50-01](docs/compat/plan-50-first-run-docs.md)). Until then, publish release
candidates only.

## One-time setup

- In Settings → Environments, create `production`. Add `thomasmeadows` as
  its required reviewer. Without a required reviewer, approval passes by
  itself. Limit deployments to the `release` and `release/**` branches.
- Extend the Protect Release ruleset to cover both `release` and
  `release/**`. Restrict updates to the maintainer. In Protect Main,
  require `gate` alongside `sign-off`. Create the `full-ci` and
  `ci-full-failure` labels.
- After the first release, make the SalesCompel GHCR package public so
  operators can pull the image.

## Short method

On `main`, move the release notes from `## [Unreleased]` to a new
`## [X.Y.Z]` heading. Keep the empty Unreleased heading above it. Sign off
the changelog commit and land it. From an up-to-date checkout of that
commit, set the version and push the annotated tag before the branch:

```sh
V=X.Y.Z
git tag -a "v$V" -m "SalesCompel v$V"
git push origin "refs/tags/v$V"
git push origin "v${V}^{commit}:refs/heads/release"
```

Review the full-suite and archive results in Actions. Approve the
`production` deployment, then check the release assets and image.

## Long method

1. **Prepare the commit.** Use an exact version heading such as
   `## [0.1.0]`. Include upgrade steps and user-visible changes. A change
   to anything the [stability promise](docs/stability.md) covers needs a
   new minor version and an entry under "Upgrading". The
   release job uses this section for its notes and appends the Docker
   instructions.
2. **Tag and advance the branch.** Use the commands above. The commit
   must carry exactly one `v*` tag, and its suffix must be a valid SemVer
   matching the heading. Pushing the tag alone starts no release.
   Advancing `release` starts the workflow. For `release`, the tagged
   commit must be reachable from `origin/main`; `release/**` patch
   branches skip that rule.
3. **Review the gates.** Tier 2 requires a full pass on this commit.
   The binaries job builds twice and compares checksums. Once both gates
   and the version check pass, open **Review deployments**, select
   **production**, and approve or reject the release.
4. **Verify publication.** After approval, Actions pushes a Linux amd64
   and arm64 image with an SBOM and provenance. It verifies and attests
   the archives, then creates the GitHub release. Download all three
   archives and `SHA256SUMS` into one directory. Run:

   ```sh
   sha256sum -c SHA256SUMS
   gh attestation verify "salescompel_${V}_linux_amd64.tar.gz" --repo occupysaas/salescompel
   docker run --rm "ghcr.io/occupysaas/salescompel:${V//+/_}" version
   ```

   The image command uses Bash. OCI tags encode the SemVer `+` as `_`.
   Check that the version and commit match the tag. The release notes give
   the PostgreSQL roles, migration commands and TLS flags for deployment.

### Release candidates and patch lines

For a candidate, use a version such as `0.1.0-rc.1` in both the heading
and the tag suffix. GitHub marks it as a prerelease. Its image gets only
the version tag. To promote it, land a new commit with the final version
heading and tag that commit. A stable release on `release` also updates
the image's minor tag and `latest`.

To patch an older minor, start from its last published tag (or the current
`release/X.Y` tip). Apply the reviewed fix, add the patch heading, and
sign off the commit. Push the new annotated tag, then fast-forward
`refs/heads/release/X.Y` to its commit. This line may diverge from
`main`. The same gates and approval apply. It updates its minor image tag
and leaves `latest` on the main release line. Bring the fix back to
`main` through a PR.

### Dry run

Choose a commit on `main` with no `v*` tag that advances `release`.
From that commit, run `git push origin HEAD:refs/heads/release`. Actions
checks the full suite, builds the development archives twice and builds
the image. It skips approval and publication. Use a later commit for the
real release so the release branch advances again.

### When something goes wrong

- If a branch push cannot fast-forward, inspect its history before doing
  anything else. Preserve published tags and branch history.
- If the version job fails with "Release blocked by open ci-full-failure
  issue(s)", the nightly full run on `main` is red. Fix the failure and
  close the issue, then rerun the workflow.
- If a gate fails, open the failed job and check its logs. For a transient
  error, rerun the failed jobs. For a code fix, land the fix and prepare a
  fresh version. Reject the deployment to stop before publication.
- If publication fails after approval, check GHCR and the GitHub release
  for partial output before retrying. If a published build is broken,
  warn operators in its notes and ship a new patch or release candidate.

## Building locally

Use the Go toolchain from `go.mod`, Node 24.22.3, GNU tar, gzip and
sha256sum. From the repository root, install the Node lab dependencies
with `npm ci --prefix compat/clients/node`. Then run:

```sh
scripts/dist.sh 0.0.0-dev
(cd dist && sha256sum -c SHA256SUMS)
docker build --build-arg VERSION=0.0.0-dev -t salescompel:dev .
docker run --rm salescompel:dev version
```

Each archive contains the binary, web assets, notices, licence texts, README
and changelog. Choose Linux amd64, Linux arm64 or macOS arm64.

## Upgrade and rollback

Take and verify a database backup before applying migrations. Keep the
previous binary and its matching web assets or image. Stop writers, take
the final backup, and use the new binary to run `salescompel migrate status`
and `salescompel migrate up` with the migration owner's connection. Start
the new server and check its version and application data.

Migrations only move forward. An older binary refuses a newer schema with
`database migration version is newer than binary`. To roll back, stop the
server, restore the pre-upgrade backup, and restart the previous binary
with its matching assets. Restoring the backup discards later writes.
