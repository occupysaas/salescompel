# Change: plan-99-ui-api-records

## Why

Lightning components, mobile apps and newer tools read and write records
through the User Interface API: one call returns a record together with its
layout, its picklists and the caller's permissions. Today every `ui-api` path
answers 404, so such a client can't work against SalesCompel.

## What Changes

- **Object info.** Serve the object directory, the object info of one object
  and of up to 2,000 objects at once, built from the caller's describe:
  hidden objects are unknown, hidden fields are left out.
- **Picklist values.** Serve the picklist values of an object for a record
  type, and of one field. Every record type gets the field's active values,
  and every field is answered as independent.
- **Layouts.** Serve the caller's `Full` layout of an object in `View`,
  `Edit` and `Create` mode, with only the fields the caller can read.
- **Record reads.** Serve one record and up to 200 records at once, with the
  fields named in `fields` and `optionalFields` and the fields of the caller's
  layout. Reads run through the SOQL engine as the caller, from a syntax tree
  built only from checked field paths.
- **Record writes.** Create, update and delete records through the same write
  path as REST. Assignment and duplicate rules follow only the UI API's own
  parameters; options that this plan can't honour safely, such as
  `Idempotency-Key` and conditional write headers, are refused.
- **record-ui.** Serve records, their object info and their layouts in one
  answer.
- **Hidden looks like missing.** A hidden object, record, field, picklist
  field or record type answers exactly as an unknown one, on every resource
  and in every batch entry, except a field named in a write body, where
  REST's message tells the two apart (G99-15); no error body of a read or a
  lookup repeats a name or an id from the request.

The [compatibility record](../../../docs/compat/plan-99-ui-api-records.md)
holds the sources, decisions D99-01…48 and gaps G99-01…15, and says which are
documented and which assumed; nothing is observed, since no org is
authorized. The
[design](../../../docs/superpowers/specs/2026-12-23-plan-99-ui-api-records-design.md)
holds the reasoning, the
[implementation plan](../../../docs/superpowers/plans/2026-12-23-plan-99-ui-api-records.md)
the tasks. Decided on 2026-12-23, for the maintainer to confirm: the first
cut serves the `Full` layout in `View`, `Edit` and `Create`, and also the
read batches and the layout resource, since they reuse the same code.

## Capabilities

### New Capabilities

- `ui-api` serves object info, picklist values, layouts and records under
  `/services/data/v65.0/ui-api/`, and writes records there, under the same
  access rules and through the same write path as REST.

## Impact

- **Code:** a new package `internal/uiapi` (parameters, ids, field paths, the
  query tree, response shapes, the `dataType` table, layout modes), tested
  without a database; in `internal/platform` a router file and one small file
  per resource group. The `sobjects` routes move out of `http.go` first, to
  keep it under 500 lines.
- **Records:** no change to `internal/records`; reads use its query path and
  describe, writes its create, update and delete.
- **REST:** unchanged. The record type check of `describe/layouts` moves into
  a helper both APIs call, and REST keeps its answers.
- **Storage:** none; no migration.
- **API:** the twelve operations in `api/candidate-openapi.yaml` with
  `x-source` pointing at the record.
- **Also:** OpenAPI traffic checks, a JSforce journey, the compatibility and
  package pages. The web app is unchanged.

Out of scope:
- Lists, related lists, list views, lookups and child records (Plan 100).
- Lightning Data Service in the browser.
- Compact and the other layout types, the `Clone` mode, form factors other
  than `Large`.
- Batch writes, idempotent writes, record defaults, actions, apps,
  favorites, file uploads.
- `ui-api` subrequests in Composite.
