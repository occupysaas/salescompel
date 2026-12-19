# Delta: flows

Literal values come from the
[D71 record](../../../../../docs/compat/plan-71-subflows-actions.md).

## ADDED Requirements

### Requirement: Subflow and Send Email activation
<!-- id: flow-38 -->
Activation SHALL accept Subflow elements and `emailSimple` actions as D71-01a
lists them outside before-save flows, SHALL refuse a missing, triggered or
self-referencing target, and SHALL refuse every other action type with
`unsupported-option` naming it. Flows deployed together SHALL activate
whatever order they are applied in.

#### Scenario: calls accepted
- **WHEN** a flow has a subflow with inputs, outputs and automatic outputs, and a Send Email action
- **THEN** it activates (TestSubflowCompiled, TestSubflowAutoOutputReference, TestEmailActionCompiled)

#### Scenario: calls refused
- **WHEN** a flow uses another action type, a fault connector on a subflow, or either element before save
- **THEN** activation is refused naming it (TestActionRefusals, TestCallsRefusedBeforeSave)

#### Scenario: targets
- **WHEN** the target is missing, triggered, inactive or in the same deploy
- **THEN** only the first two are refused (TestCheckTargets, TestDeployParentAndChildTogether, TestDeployFlowCycle)

### Requirement: Subflow execution
<!-- id: flow-39 -->
A subflow SHALL run the child's active version for the whole group of
interviews on the parent's transaction, limits and step budget, and a failed
child SHALL fail its parent with the child's error, undoing that interview
only. Nesting SHALL stop at 25.

#### Scenario: values
- **WHEN** a parent passes inputs and reads outputs
- **THEN** they follow D71-02a (TestSubflowInputsOutputs, TestSubflowAutoOutputs, TestSubflowNullText)

#### Scenario: bulk
- **WHEN** 150 interviews each run one Get Records in the child
- **THEN** one query is charged and all finish (TestSubflowBulkified, TestSubflowAfterSaveChargedOnce)

#### Scenario: failure
- **WHEN** one of three children fails
- **THEN** the other two interviews commit (TestSubflowFailure)

#### Scenario: cycle
- **WHEN** A calls B and B calls A
- **THEN** the interview fails at the nesting limit (TestSubflowCycleStops)

### Requirement: Send Email
<!-- id: flow-40 -->
The Send Email action SHALL queue its message in the flow's transaction, SHALL
charge the daily allowance and refund it when the transaction rolls back, and
SHALL fault with Plan 52's messages. Mail workers SHALL send only committed
messages, retry failures, and never let two workers send one message.

#### Scenario: commit and rollback
- **WHEN** the transaction commits, or rolls back
- **THEN** one message is queued, or none is and the allowance is refunded (TestFlowEmailQueuedWithSave, TestFlowEmailRolledBack)

#### Scenario: allowance
- **WHEN** the allowance runs out within a batch
- **THEN** the remaining interviews fault (TestFlowEmailAllowanceExhausted)

#### Scenario: delivery
- **WHEN** the relay fails, or a worker dies
- **THEN** the message is retried with the same Message-ID, then logged as failed (TestOutboxRetriesThenFails, TestOutboxReclaimKeepsMessageID)

### Requirement: Run log
<!-- id: flow-41 -->
Every unhandled flow failure SHALL be logged once with its flow, version,
element and error, even when its transaction rolls back. Entries SHALL be kept
30 days and at most 10,000 per tenant, and SHALL be read and deleted with
Modify All Data only.

#### Scenario: each entry point
- **WHEN** a flow fails in a REST, Composite, Collections, action, Bulk or scheduled run
- **THEN** its failure is logged (TestFlowFailureLoggedREST and its siblings, TestFlowFailureLoggedOncePerRow)

#### Scenario: access
- **WHEN** the caller lacks Modify All Data
- **THEN** the answer is 403 (TestFlowFailuresAccess)

### Requirement: Flow error emails
<!-- id: flow-42 -->
Failures SHALL be emailed to the version's last modifier or to the configured
addresses, one email per flow version and flush, at most 10 per version and
hour, without charging the daily allowance.

#### Scenario: recipients
- **WHEN** the setting is empty, or lists addresses
- **THEN** the last modifier, or those addresses, receive it (TestFlowErrorEmailRecipients)

#### Scenario: volume
- **WHEN** 200 interviews fail in one flush, or an 11th flush fails within an hour
- **THEN** one email lists them, or none is sent and the log says so (TestFlowErrorEmailGroupsAndCaps)
