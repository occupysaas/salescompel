# Two-tier CI and release pipeline

## Why

Running seven acceptance groups on every pull request duplicates work and exposes unrelated changes to failures. Catalog-wide regressions can still originate outside the files a pull request edits. Releases need evidence for the exact commit that users download.

## What Changes

Require an affected-tests gate and an always-run core for pull requests. Run full acceptance on changed main revisions and require a green full run for release. Build reproducible archives and a multi-architecture image, then publish after maintainer approval.

## Impact

The change affects Actions workflows, branch protection, acceptance selection, packaging and the maintainer release procedure. The [compatibility record](../../../docs/compat/plan-49-release-pipeline.md) identifies gate inputs, core tests, packaging prerequisites and four gaps.
