# Delta: workflow-rules

Literal values come from the
[D73 record](../../../../../docs/compat/plan-73-workflow-rules.md).

## ADDED Requirements

### Requirement: Deploying workflow rules
<!-- id: workflow-01 -->
A deployed `Workflow` file SHALL be merged by name into the object's rules and
actions. A declared-active rule SHALL be activated only when it has an action
that can run and its criteria, updates and time triggers are supported
(D73-01a); otherwise it SHALL be stored inactive with a Warning. A rule that
runs without some of its actions SHALL give a Warning naming each.

#### Scenario: partial file
- **WHEN** a file leaves out some of the object's rules
- **THEN** they stay, with their active state and pending items (TestWorkflowDeployMerges, TestWorkflowMergeKeepsIDs)

#### Scenario: unsupported rule
- **WHEN** a rule can't run
- **THEN** it is inactive and the Warning says why (TestCheckWorkflowRule, TestWorkflowDeployUnrunnableStaysInactive)

#### Scenario: partly runnable rule
- **WHEN** a rule has a field update and an email alert
- **THEN** it runs, and the Warning names the alert (TestWorkflowDeployPartialRuleWarns)

### Requirement: Retrieving and deleting
<!-- id: workflow-02 -->
`Workflow` and its child types SHALL be retrievable and deletable by name,
with each rule's real active state. Deleting a rule SHALL delete its pending
actions; deleting an action in use SHALL be refused.

#### Scenario: round trip
- **WHEN** a retrieved file is deployed to another tenant
- **THEN** a second retrieve gives the same content (TestWorkflowRoundTrip)

#### Scenario: children
- **WHEN** one rule or action is named in a destructive change
- **THEN** only it is deleted (TestWorkflowDestructiveChild, TestWorkflowDestructiveInUse, TestWorkflowDestructiveDropsItems)

### Requirement: When rules fire
<!-- id: workflow-03 -->
The active rules SHALL be judged on the saved record before any of their
actions run, by trigger type, criteria and formula as D73-02a says, on every
ordinary create and update and on a master's save after a roll-up. An object
without workflow rules SHALL cost no query.

#### Scenario: trigger types
- **WHEN** a record enters, stays in and leaves the criteria
- **THEN** each trigger type fires as observed (TestWorkflowTriggerTypes, TestWorkflowReparentFires)

#### Scenario: blanks and dates
- **WHEN** a criterion compares a blank field or a date
- **THEN** it follows D73-02a (TestWorkflowCriteria)

#### Scenario: other paths
- **WHEN** a load, a conversion or a recursive save writes the record
- **THEN** no rule runs (TestWorkflowSkippedPaths, TestWorkflowLoadSkips)

#### Scenario: roll-ups
- **WHEN** a child's save changes a roll-up total
- **THEN** the master's rules are judged (TestWorkflowMasterRollupFires)

### Requirement: Field updates
<!-- id: workflow-04 -->
The updates of the rules that fired SHALL be applied in one second save in
system access that runs triggers, derived fields, roll-ups and sharing, and
skips custom validation, duplicate rules, assignment rules and flows. Updates
marked to re-evaluate SHALL judge the remaining rules again, at most 5 more
times, each rule firing once. Masters SHALL be locked before the record.

#### Scenario: second save
- **WHEN** an update sets a stage, an amount or an owner
- **THEN** derived fields, roll-ups and shares follow (TestWorkflowUpdateDerivedFields, TestWorkflowUpdateMovesRollup, TestWorkflowUpdateOwnerDropsShares)

#### Scenario: re-evaluation
- **WHEN** rules change each other's fields
- **THEN** the save ends with each rule fired at most once (TestWorkflowReevaluation, TestWorkflowReevaluationStops)

#### Scenario: locks
- **WHEN** a rule's update can write to a master, or move its roll-up
- **THEN** the save locks that master before the record (TestWorkflowMasterLockOrder, TestWorkflowDeleteLockOrder)

### Requirement: Tasks
<!-- id: workflow-05 -->
A rule's tasks SHALL be created after its field updates through the normal
save path, with the fields, assignee and due date of D73-05a, once per
successful row.

#### Scenario: task
- **WHEN** a rule with tasks fires
- **THEN** the tasks exist with their assignee and due date (TestWorkflowTask, TestWorkflowTaskRunsAutomation)

#### Scenario: partial success
- **WHEN** one row of a batch fails
- **THEN** the other rows have one task and one pending action each (TestWorkflowPartialSuccessNoDuplicates)

### Requirement: Time-dependent actions
<!-- id: workflow-06 -->
A fired rule's time triggers SHALL be queued with their due time, re-timed
when their date field changes, and deleted when the record no longer matches,
is deleted, or is edited after the rule was deactivated. The worker SHALL
check the criteria and the due time again before it acts, and SHALL act once.

#### Scenario: queue
- **WHEN** a date moves or the record stops matching
- **THEN** the item moves or goes (TestWorkflowRetime, TestWorkflowCancelNoLongerMatches, TestWorkflowCancelInactiveOnEdit, TestWorkflowDeleteDropsItems)

#### Scenario: recheck
- **WHEN** a save that skipped the rules made the record stop matching
- **THEN** the due item is dropped (TestWorkflowItemRecheckedAtRun)

#### Scenario: failure
- **WHEN** an item fails
- **THEN** it is retried and then shown as failed (TestWorkflowItemRetriesThenFails)

### Requirement: Workflow rules in Setup and the dry run
<!-- id: workflow-07 -->
An administrator with Modify All Data SHALL be able to list rules, see which
actions don't run and why, switch rules on and off, and list and delete
pending actions. The dry run SHALL report each active rule as whole, partial
(`workflow-action-not-run`) or not runnable (`automation-inactive`).

#### Scenario: API
- **WHEN** a user without Modify All Data calls it
- **THEN** it is refused (TestWorkflowRulesAccess, TestWorkflowRulesAPI, TestWorkflowRulesActivate)

#### Scenario: dry run
- **WHEN** an export holds active rules
- **THEN** each is reported by what will run (TestDryRunWorkflow)
