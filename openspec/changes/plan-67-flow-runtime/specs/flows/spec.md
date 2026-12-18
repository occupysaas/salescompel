# Spec: flows

## Purpose

Run active autolaunched flows the way Salesforce does, for the elements and
options the checker accepts. Literal values come from the
[D67 record](../../../../../docs/compat/plan-67-flow-runtime.md). The
approved Plan 67 design is binding.

## ADDED Requirements

### Requirement: Checking and activation
<!-- id: flow-01 -->
Activation SHALL compile the version against the tenant's catalog and refuse
it, with one reason per element or option, when it uses an element, option,
operator, field or reference the runtime can't run, reachable or not.

#### Scenario: unknown option
- **WHEN** a flow's assignment carries an element the checker doesn't know
- **THEN** activation is refused with code `unsupported-option` naming it (TestRefusesUnknownOption)

#### Scenario: missing field
- **WHEN** a Get Records filters on a field the tenant doesn't have
- **THEN** activation is refused with `invalid-reference` and the version stays inactive (TestActivateUsesCatalog)

### Requirement: Values and logic
<!-- id: flow-02 -->
Variables, constants, formulas and text templates SHALL hold Salesforce's
flow values: Null distinct from empty text, Add on Null as zero or empty,
numbers exact with scale applied when shown or output.

#### Scenario: probe flow logic
- **WHEN** the probe flow runs in `basic` mode with observation 3's inputs
- **THEN** the outputs equal observation 3's (TestBasicModeMatchesObservation, TestScaleAppliesOnShowAndOutput)

### Requirement: Batched interviews and limits
<!-- id: flow-03 -->
All interviews of one call SHALL share one transaction and the Plan 65
limits. A record element SHALL run once for the interviews waiting at it,
counting one query or statement. A limit the element would reach SHALL fail
it before it runs, as a fault its connector can catch; an unhandled limit
SHALL fail every interview of the call.

#### Scenario: bulkified query
- **WHEN** two interviews each run one Get Records 60 times
- **THEN** both succeed (TestQueryLoopBulkified, TestTwoThousandInterviewsOneQuery)

#### Scenario: caught limit
- **WHEN** a Get Records with a fault connector would make the 101st query
- **THEN** the fault path runs with `Too many SOQL queries: 101` and later writes commit (TestCaughtLimitContinues)

#### Scenario: runaway loop
- **WHEN** a flow cycles without touching records
- **THEN** the call stops at 1,000,000 steps with the unhandled-limit result (TestRunawayLoopStops)

### Requirement: Faults and partial success
<!-- id: flow-04 -->
A failing row SHALL affect only its interview: its fault path runs, or the
interview fails and only its writes roll back.

#### Scenario: unhandled failure
- **WHEN** one of three interviews fails a create without a fault path
- **THEN** the other two keep their records (TestUnhandledFailureRollsBackOnlyItsInterview)

#### Scenario: grouped write fault
- **WHEN** one row of a grouped create fails and its interview has a fault connector
- **THEN** the other rows are saved and the interview continues on the fault path (TestGroupedWriteFaultOneInterview)

### Requirement: Run modes
<!-- id: flow-05 -->
A flow SHALL run in user context unless `runInMode` names a system mode;
system with sharing SHALL skip object and field permissions but keep sharing.

#### Scenario: modes
- **WHEN** the same lookup runs under each mode for a user without access
- **THEN** user mode sees nothing, with sharing sees the shared record, without sharing sees all (TestRunModes)

### Requirement: Actions API
<!-- id: flow-06 -->
`/services/data/v65.0/actions/custom/flow` SHALL list, describe and invoke
active autolaunched flows with the record's shapes, input checks, statuses
and the 2000-input limit.

#### Scenario: statuses
- **WHEN** a call mixes failing and succeeding interviews, or all fail, or names an unknown flow
- **THEN** it returns 200, 400, and 400 `MISSING_RECORD` (TestFlowActionInvokeStatuses, TestInputErrorsPerInterview)
