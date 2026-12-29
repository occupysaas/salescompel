# Change: plan-105-external-services

## Why

An `ExternalServiceRegistration` deployed today is kept as raw bytes: nothing checks it, nothing retrieves it from a model, and a flow that calls one of its actions can't be activated, because flows accept only `emailSimple`. The callout runtime of Plan 104 exists, but nothing calls it. Orgs that use External Services or the flow HTTP Callout can't move until their registrations deploy and their actions run.

## What Changes

- **Registrations as metadata.** `ExternalServiceRegistration` deploys, retrieves and deletes through the Metadata API from its own tables and is managed in Setup, bound to a Named Credential. Retrieve returns the original document byte for byte.
- **Conversion.** OpenAPI 2.0 and 3.0 input, JSON or YAML, is converted to an equivalent OpenAPI 3.2 document, which the server stores, serves and runs. Native 3.2 input is checked against an allowlist. A construct that can't be converted without changing behavior blocks the registration with a code and a JSON pointer. YAML is read with `go.yaml.in/yaml/v3` under a node budget.
- **Core subset** (the Director, 2026-12-26): primitives, enums, objects, arrays, maps, path, query and header parameters, JSON, form and text bodies. `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks, binary bodies and the any-type schema are refused by name.
- **Flow actions.** Each active operation is an `externalService` flow action typed by generated Apex-defined types. Flows gain Apex-defined variables.
- **HTTP Callout.** A `SchemaInferred` registration with one operation, inferred from sample JSON, created in Setup or deployed; a status of 300 or more faults.
- **Safe callouts.** A callout runs only when its transaction segment has written nothing. Callout graphs run through a segment driver on the REST, screen and queued paths, which commits before each callout, holds no transaction, lock or records connection while it waits, and checks the catalog after it. One budget per interview; a process-wide limit of 64 callouts in flight.

The [compatibility record](../../../docs/compat/plan-105-external-services.md) holds the sources, decisions D105-01…18 and the gaps G105-01…12, and says which are documented and which assumed. The [design](../../../docs/superpowers/specs/2026-12-26-plan-105-external-services-design.md) and the [implementation plan](../../../docs/superpowers/plans/2026-12-26-plan-105-external-services.md) hold the details. The plan and this change are committed together before the plan's Task 1 as `docs(plan-105): implementation plan and OpenSpec change`.

## Capabilities

### New Capabilities

- `external-services` stores External Service registrations, converts their OpenAPI documents to 3.2, derives their operations and types, and moves them through the Metadata API and Setup.
- `flow-callouts` runs External Service and HTTP Callout actions from flows through Named Credentials, in transaction segments, under one budget per interview.

## Impact

- **Storage:** a migration with `sc_setup.external_service_registrations` and `sc_setup.external_service_operations`, and two busy-mark columns on `sc_flow.interviews`.
- **Catalog:** every registration change raises `sc_catalog.revisions` and `sc_setup.revisions`, so cached flow definitions and running interviews see it.
- **Metadata:** an applier ranked after Named Credentials and before permission sets and flows, a generated retrieve, delete guards for registrations and the Named Credentials they name, dry-run codes `external-service-converted` and `external-service-blocked`, a one-time conversion of stored rows.
- **Code:** new packages `internal/openapi`, `internal/extsvc` and the leaf `internal/calloutpath` (Plan 104's path check, moved); changes in `internal/metadata` (the snapshot carries the models), `internal/flow`, `internal/flow/run`, `internal/flow/interviews`, `internal/flow/schedule`, `internal/records`, `internal/callout`, `internal/metadeploy`, `internal/dryrun`, `internal/platform`.
- **Dependency:** `go.yaml.in/yaml/v3`.
- **API:** Setup endpoints under `candidate/externalServices`.
- **Also:** a Setup page, five locales, client and browser coverage, the compatibility pages.

Out of scope:
- `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks and asynchronous operations, binary bodies and file transfer, the any-type schema.
- Apex use of External Services; agent, bot and OmniStudio actions; provider types other than `Custom`, `Standard` and `SchemaInferred`; `schemaUrl` registrations without an inline schema.
- The REST `actions` resources for external service actions; the Flow Builder canvas; the Transform element; `NewTransaction`; the Pause element in autolaunched flows.
