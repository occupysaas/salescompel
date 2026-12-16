# Records

## ADDED Requirements

### Requirement: Ordered record writes

Create, update and upsert SHALL use the same stage order. Delete and undelete SHALL follow their own ordered sequences.

#### Scenario: TestSaveStageOrder

- **WHEN** a row enters the save sequence
- **THEN** preparation and before-save work precede validation and storage, and after-save work precedes roll-ups and sharing.

### Requirement: Automation slots

The service SHALL reserve named automation stages and support object-specific and wildcard registration.

#### Scenario: TestSlotRunsForObjectAndStar

- **WHEN** both registrations match a row
- **THEN** both functions run at the registered stage.

### Requirement: Existing record behavior

System hooks, field checks, custom validation and roll-ups SHALL execute at their assigned stages.

#### Scenario: TestMasterCalculationFollowsDetailAfterSave

- **WHEN** a detail changes a roll-up
- **THEN** after-save hooks on the detail run before master calculation.

### Requirement: Common write paths

REST and app writes, Composite, Collections, Tree, Graph, Batch, Bulk and load SHALL invoke the record sequences with the applicable masks.

#### Scenario: TestLoadNoSlotsNoMasterSave

- **WHEN** a load writes a detail
- **THEN** load skips automation slots and defers derived roll-ups.

### Requirement: Transaction context

Each transaction unit SHALL own its counters, depth, record entry counts and chunk state. Graphs and Batch subrequests SHALL use independent units.

#### Scenario: TestGraphUnitsIndependent

- **WHEN** separate graphs issue automation queries
- **THEN** each graph has its own query allowance.

### Requirement: Changed masters

Each master whose aggregate changes SHALL save once at chunk end. A Collections request and each Composite subrequest SHALL each be one chunk. Partial-success processing SHALL attribute a failed master rule to every row that changed that master.

#### Scenario: TestCollectionsPartialMasterFailureRetries

- **WHEN** details change two masters and only one final total breaks its rule
- **THEN** rows for the failing master receive the rule error and the other rows commit with their totals.

#### Scenario: TestCompositePartialMasterPerSubrequest

- **WHEN** a partial-success Composite request takes a master over its rule in one subrequest and back in the next
- **THEN** the first subrequest fails with the master's error and the second commits.

#### Scenario: TestCompositeAllOrNoneMasterPerSubrequest

- **WHEN** an all-or-none Composite subrequest takes a master over its rule
- **THEN** that subrequest gets the master's error, the others PROCESSING_HALTED, and nothing is stored.

### Requirement: Governor limits

Automation SHALL be limited to 100 queries (200 in a Bulk API chunk), 50,000 query rows, 150 DML statements and 10,000 DML rows per unit. A limit failure SHALL roll back the unit.

#### Scenario: TestLimitFailsWholeUnit

- **WHEN** automation exceeds a limit in a partial-success unit
- **THEN** all rows in the unit fail, including earlier writes.

#### Scenario: TestBulkQueryLimitIs200

- **WHEN** automation in a Bulk chunk issues 200 queries, then 201
- **THEN** 200 succeed and the 201st fails with LIMIT_EXCEEDED.

### Requirement: Re-entry

The service SHALL limit nested save depth to 16 and track after-save entries per record.

#### Scenario: TestDepthLimitRollsBackChain

- **WHEN** automation reaches depth 17
- **THEN** the unit rolls back with maximum trigger depth exceeded.

### Requirement: Explicit save modes

Automation SHALL select user or system mode. User mode SHALL enforce access and sharing. Validation rules SHALL apply in both modes.

#### Scenario: TestSystemModeRunsRules

- **WHEN** system-mode automation submits a row violating a custom rule
- **THEN** validation rejects the row.

### Requirement: Compatibility record

The project SHALL record source classifications, decisions, gaps and unresolved observations for the order of execution.

#### Scenario: TestRESTMasterFailure

- **WHEN** a detail insert breaks a master rule
- **THEN** the compatibility record identifies the rule failure as a behavior change and distinguishes candidate attribution from pending reference observations.
