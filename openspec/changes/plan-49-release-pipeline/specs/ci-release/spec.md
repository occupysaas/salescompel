# CI and release

## ADDED Requirements

### Requirement: Pull request verification

Tier 1 SHALL run on pull requests and manual dispatch. The required gate SHALL require successful selected jobs and permit skips for unaffected jobs. Every PR SHALL run build, vet, formatting, file-size, DCO, web and Node type checks, web unit tests and the named core. The selector SHALL report changed paths, selected packages and groups, and reasons. Affected Go packages and their reverse dependents SHALL run under the race detector.

#### Scenario: Web-only edit

- **WHEN** a PR edits web/src/x.vue
- **THEN** the always-run checks and web and browser groups run.

#### Scenario: Full selection

- **WHEN** the PR carries full-ci, changes a shared full-suite input, deletes a Go package or lacks a merge base
- **THEN** the selector requests the full suite and reports the reason.

### Requirement: Full verification

Tier 2 SHALL run every group and the full Go race suite on nightly, manual or release requests. Nightly CI SHALL skip a main revision with a completed success or failure. Full-suite failure SHALL open or update one ci-full-failure issue with the run, failed jobs and commits since the last green run. An open failure issue SHALL block release.

#### Scenario: Prior nightly was cancelled

- **WHEN** the current main revision has no completed success or failure
- **THEN** nightly CI runs the full suite.

### Requirement: Quarantine

Quarantine entries SHALL identify the Go or Playwright test, issue and review-by date. Tier 1 SHALL skip listed tests. Tier 2 SHALL run and report them without failing on their quarantined results. Infrastructure steps MAY retry once. Test steps SHALL never retry.

#### Scenario: Expired entry

- **WHEN** a review-by date has passed or a line is malformed
- **THEN** selection fails and identifies the entry.

### Requirement: Release eligibility and approval

Pushes to release or release/** SHALL start release verification. Tagged releases SHALL require exactly one valid semver v* tag, its changelog section, successful full verification of that exact commit and successful archive builds. The release branch SHALL require main ancestry. Patch branches under release/** MAY release older lines. Publishing SHALL require maintainer approval in the production environment.

#### Scenario: Untagged dry run

- **WHEN** an untagged commit is pushed to release
- **THEN** gates and builds run and the workflow finishes without requesting approval or publishing artifacts to release channels.

#### Scenario: Reuse full verification

- **WHEN** the exact release revision already has a green full-suite result
- **THEN** the release gate may reuse that result.

### Requirement: Release artifacts

The pipeline SHALL produce reproducible linux/amd64, linux/arm64 and darwin/arm64 archives containing the binary, web/dist, LICENSE, NOTICE, THIRD_PARTY_NOTICES.md, README.md and CHANGELOG.md. The binary SHALL report version, commit and build time. Publication SHALL verify SHA256SUMS, attest archives and publish release notes with Docker instructions. The non-root GHCR image SHALL serve built assets on amd64 and arm64 and include provenance and an SBOM.

#### Scenario: Prerelease

- **WHEN** the maintainer approves an -rc.N or -beta.N release
- **THEN** GitHub marks it as a prerelease and the image receives its exact version tag. Only stable releases update X.Y and latest.

#### Scenario: Rollback

- **WHEN** an operator must revert an upgrade that applied forward-only migrations
- **THEN** the documented procedure restores the pre-upgrade database backup and starts the previous binary.
