# Spec: flow-storage

## ADDED Requirements

### Requirement: Deploy and retrieve flows with versions

`Flow` and `FlowDefinition` SHALL deploy and retrieve through the Metadata API. A retrieve SHALL return each deployed file's bytes unchanged. A bare-name `Flow` deploy with bytes equal to the latest version SHALL change nothing, and with other bytes SHALL add the next version. `X-n` SHALL replace an inactive version n, create version n when n is one above the latest, and fail the component otherwise.

#### Scenario: a changed flow adds a version

- **WHEN** flow `X` is deployed twice with different bytes and then `X-1` is retrieved
- **THEN** `X` has versions 1 and 2 and `X-1` comes back with the first deploy's bytes.

#### Scenario: an active version is not replaced

- **WHEN** `X-1` is deployed while version 1 is active
- **THEN** the component fails with a message naming the version and nothing changes.

### Requirement: At most one active version, and only one that runs

Every flow SHALL keep numbered versions with at most one active. A version SHALL become active only through the activation path, and only when the support check passes. A declared status or `activeVersionNumber` SHALL never make a version active by itself.

#### Scenario: a declared-active flow stays inactive

- **WHEN** a flow with `<status>Active</status>` and a `FlowDefinition` with `activeVersionNumber` 1 are deployed
- **THEN** the deploy succeeds, the component carries a Warning naming the reason, and the app, both views and the dry run report the flow inactive.

### Requirement: Support check

The support check SHALL name each element of a version the runtime can't run, with a reason, in document order. Until the runtime registers support, every element SHALL report that flows don't run yet.

#### Scenario: no runtime yet

- **WHEN** a version with a start element and a record update is checked
- **THEN** the report is not supported and lists both elements with the reason `runtime-missing`.

### Requirement: Activation and deactivation

Activation and deactivation SHALL be available through the Metadata API (`status`, `FlowDefinition.activeVersionNumber`, where the definition wins) and through `candidate/flows` for users with Modify All Data. A refused activation SHALL leave the flow inactive and return the check's reasons. An activation or deactivation through `candidate/flows` SHALL be queued as a `flow-activation` job that the metadata worker runs in the owner transaction; the request SHALL wait for it and answer 503 `SERVER_UNAVAILABLE`, with nothing changed by the request itself, when the job has not finished within 30 seconds.

#### Scenario: no metadata worker

- **WHEN** an administrator activates a version through `candidate/flows` while no metadata worker runs
- **THEN** the response is 503 `SERVER_UNAVAILABLE` and the flow stays inactive.

#### Scenario: activation refused in the app

- **WHEN** an administrator activates version 1 through `candidate/flows`
- **THEN** the response is 409 `FLOW_NOT_SUPPORTED` with the report, and the flow stays inactive.

### Requirement: Flows page in Setup

The app SHALL list the flows with their type and their active and latest versions, and show each flow's versions with their real and declared status and the reasons a version can't be activated.

#### Scenario: disabled activation

- **WHEN** an administrator opens a flow whose versions the runtime can't run
- **THEN** Activate is disabled and its reason is shown.

### Requirement: Read-only flow views

`FlowDefinitionView` and `FlowVersionView` SHALL be queryable and describable by users with Modify All Data or View All Data, and SHALL never be created, edited, deleted or retrieved by id. A `FlowVersionView` query without a top-level filter on `DurableId` or `FlowDefinitionViewId` SHALL fail with `MALFORMED_QUERY`.

#### Scenario: unfiltered version query

- **WHEN** a client runs `SELECT Id FROM FlowVersionView`
- **THEN** the query fails with `MALFORMED_QUERY`, "a filter on a reified column is required".

#### Scenario: write refused

- **WHEN** a user with Modify All Data creates a `FlowDefinitionView` through REST, Composite, Collections or Bulk
- **THEN** the write fails.

### Requirement: Dry run names the reasons

The dry run SHALL report a declared-active `Flow` or a `FlowDefinition` with `activeVersionNumber` above 0 as `flow-inactive` (Blocker) and other flows as `flow-stored` (Warning), with the support check's first reasons in the message.

#### Scenario: an active flow in the source org

- **WHEN** a bundle holds a flow with `<status>Active</status>`
- **THEN** the dry run reports `flow-inactive` and names the elements that can't run.
