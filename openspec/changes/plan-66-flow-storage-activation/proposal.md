# Change: plan-66-flow-storage-activation

## Why

A deployed flow is one opaque row today: no versions, no status, and nothing but the dry run knows it exists. A Flow runtime (Plan 67) needs real flow definitions with numbered versions, at most one active version per flow, and an activation step that refuses what the runtime can't run, so an org never believes an unsupported flow is running.

## What Changes

Store flows as definitions with numbered versions in two catalog tables and move the stored `Flow` and `FlowDefinition` rows into them. Deploy and retrieve both types with versions, byte for byte. Add a support check that names every element the runtime can't run, and one activation path, used by deploy and the app, that refuses what the check refuses. Serve `FlowDefinitionView` and `FlowVersionView` read-only through SOQL and describe, add a Setup → Flows page and `candidate/flows`, and name the check's reasons in the dry run. The [compatibility record](../../../docs/compat/plan-66-flow-storage-activation.md) holds the sources, gaps G1–G8 and decisions Q66-01…03.

## Capabilities

### New Capabilities

- `flow-storage` stores flow versions, reports their real status, and activates a version only when the runtime can run it.

## Impact

Adds a migration (`flow_definitions`, `flow_versions`), the `internal/flow` package, Metadata API appliers for `Flow` and `FlowDefinition`, two read-only views in the catalog, SOQL and policy, the `candidate/flows` routes and API description, a Setup page, dry-run rules and client coverage. Running flows, a flow builder, the Tooling objects, paused interviews and flow tests stay out of scope.
