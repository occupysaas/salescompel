# Delta: flows

Literal values come from the
[D74 record](../../../../../docs/compat/plan-74-process-builder.md).

## ADDED Requirements

### Requirement: Compiling processes
<!-- id: processes-01 -->
A process SHALL be accepted only when every element can run (D74-01). Otherwise it SHALL be stored inactive with every reason.

#### Scenario: supported process
- **WHEN** a file has the surveyed shape
- **THEN** it compiles (TestCompileProcess, TestCompileInvocableProcess)

#### Scenario: unsupported element
- **WHEN** one element can't run
- **THEN** the process is refused and every reason is listed (TestCompileProcessRefusals)

#### Scenario: related record
- **WHEN** an element reads a field through a lookup
- **THEN** the value is read when the element runs (TestRelatedFieldReads)

### Requirement: Running on saves
<!-- id: processes-02 -->
Active processes SHALL run after workflow rules and before after-save flows, on every write path except data loads and roll-up saves (D74-02).

#### Scenario: write paths
- **WHEN** a record is saved through REST, Composite, Collections or Bulk
- **THEN** its processes run once (TestProcessWritePaths)

#### Scenario: failure
- **WHEN** an action fails
- **THEN** the save fails with CANNOT_EXECUTE_FLOW_TRIGGER and names the process (TestProcessError)

### Requirement: Repeats
<!-- id: processes-03 -->
A save made by a process SHALL run processes with the repeat option again, at most 6 times per process, record and transaction (D74-03).

#### Scenario: own update
- **WHEN** a process updates its own record
- **THEN** it runs once without the option and 6 times with it (TestProcessRepeats)

#### Scenario: flow's update
- **WHEN** an after-save flow updates the record
- **THEN** no process repeats (TestProcessNotRepeatedByFlow)

### Requirement: Launching flows
<!-- id: processes-04 -->
A process SHALL launch only an active flow or invocable process that can run (D74-04).

#### Scenario: same deploy
- **WHEN** a process and its flow are in one deploy
- **THEN** both are activated, whatever their order (TestDeployProcessWithLaunchedFlow)

#### Scenario: inactive target
- **WHEN** the flow is deactivated later
- **THEN** the save fails for every user (TestLaunchInactiveFailsForAdmin)

### Requirement: Scheduled actions
<!-- id: processes-05 -->
A wait SHALL queue one item per event in the save's transaction. Edits SHALL cancel and re-time waiting items (D74-05).

#### Scenario: criteria left
- **WHEN** an edit leaves the criteria of an onAllChanges process
- **THEN** the item is deleted (TestProcessCancels)

#### Scenario: date moved
- **WHEN** an edit moves the date
- **THEN** the item moves with it (TestProcessRetimes)

#### Scenario: due
- **WHEN** an item is due
- **THEN** its actions run once, under the version that queued it (TestProcessItemRuns, TestProcessItemTwoWorkers)

#### Scenario: deletion
- **WHEN** a version has waiting items
- **THEN** it can't be deleted or replaced (TestDeleteVersionWithWaitingItems, TestReplaceVersionWithWaitingItems)

### Requirement: Showing processes
<!-- id: processes-06 -->
Setup SHALL name processes as such, and the dry run SHALL say whether each active process can run (D74-06).

#### Scenario: dry run
- **WHEN** an import has an active process that can't run
- **THEN** it is reported as flow-inactive with its reasons (TestDryRunProcess)
