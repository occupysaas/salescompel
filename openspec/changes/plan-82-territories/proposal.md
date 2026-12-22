# Change: plan-82-territories

## Why

Larger sales teams divide accounts by territory, and territories grant access. An imported org's territories are stored and not enforced today, so users see fewer records than in Salesforce, and the dry run reports them as not enforced.

## What Changes

Add the Enterprise Territory Management objects as setup objects: models (one active), types, territories in a hierarchy, user and account assignments, and account assignment rules with their items and territory links. Give the users of a territory in the active model access to its accounts and to the accounts of the territories below it, with the territory's levels for accounts, opportunities and contacts, by adding terms to the access predicate that every read and write path uses. Run active assignment rules when an account is saved and on demand. Deploy, retrieve and delete the four territory metadata types. Report them as supported in the dry run, and load territory data by name. Add Setup → Territories to the app. The [compatibility record](../../../docs/compat/plan-82-territories.md) holds the sources, decisions D82-01…15 and gaps G82-01…18.

## Capabilities

### New Capabilities

- `territories` models sales territories and enforces the access they give.

## Impact

Adds migration `0048_territories.sql` (eight tables in `sc_setup`, two columns on `sc_setup.groups`, the `AccountShare` view), `internal/metadata/seed_territory.go`, `internal/records/setup_write_territory.go` and `territory_rules.go`, `internal/metadeploy/territories.go`, `internal/load/territories.go`, `internal/platform/http_territories.go` and the Setup pages. Changes the sharing closure, the access predicate, the archive splitter's component names for `territory2Models/`, the load plan and the OpenAPI document. Forecasts by territory, opportunity and lead assignment, and editing the hierarchy in the app stay out of scope.
