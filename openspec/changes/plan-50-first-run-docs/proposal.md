# Change: plan-50-first-run-docs

## Why

The first release, `0.1.0`, is for teams trying SalesCompel for the first time. Today a first run takes a dozen manual steps spread across the operator guides, the README is written for contributors, the gaps are spread across forty per-plan records, and nothing says what may change between releases.

## What Changes

A Compose file at the repository root starts PostgreSQL, the migrations, the first admin, the server and the metadata worker with one command, from the released image or from a source build. `salescompel user create` gains `SALESCOMPEL_IF_EXISTS=keep` so that a second start changes nothing. A CI workflow starts the stack and signs in. New pages: a quickstart, a deployment guide, a compatibility page that lists gaps first, a guide to migrating from Salesforce, and the `0.x` stability promise. The README opens for users. The [record](../../../docs/compat/plan-50-first-run-docs.md) holds the observations and decisions D50-xx.

## Capabilities

### New Capabilities

- `first-run-docs` gives a new team a one-command local start and the documents to deploy, evaluate and migrate.

## Impact

Adds `compose.yaml`, `compose.build.yaml`, `.env.example`, `deploy/compose/init-db.sh`, `scripts/check-compose.sh`, `.github/workflows/compose.yml` and six documentation pages. Changes `cmd/salescompel/admin.go` and `internal/platform/oauth_store.go` (`user create`), `full.yml`, `README.md`, `CHANGELOG.md`, `RELEASING.md`, `CONTRIBUTING.md` and `.github/release-docker.md`. No migration, API or UI change.
