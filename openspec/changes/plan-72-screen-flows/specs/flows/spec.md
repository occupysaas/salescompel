# Delta: flows

Literal values come from the
[D72 record](../../../../../docs/compat/plan-72-screen-flows.md).

## ADDED Requirements

### Requirement: Screen flow activation
<!-- id: flow-43 -->
Activation SHALL accept flows of type `Flow` with the fields, components and
choices of D72-01, and SHALL refuse every other one with `unsupported-option`
naming it. Screen flows SHALL stay out of the actions API.

#### Scenario: accepted
- **WHEN** a screen flow uses only supported fields
- **THEN** it activates (TestScreenProbesCompile, TestDeployScreenFlowActivates)

#### Scenario: refused
- **WHEN** it uses a password field, a section, a name component or a custom component
- **THEN** activation names each one (TestScreenFieldRefusals)

#### Scenario: not an action
- **WHEN** the actions API lists or describes flows
- **THEN** the screen flow isn't there (TestScreenFlowNotAnAction, TestListActiveExcludesScreenFlows)

### Requirement: Steps of a screen flow
<!-- id: flow-44 -->
A run SHALL stop at each screen and continue from it. Previous SHALL show the
earlier screen with its answers and SHALL undo nothing. A failed step SHALL
keep none of its own record changes and SHALL log one failure.

#### Scenario: forward
- **WHEN** a person answers each screen
- **THEN** the flow reaches its end (TestScreenRunStopsAndContinues, TestScreenStateSurvivesJSON)

#### Scenario: back
- **WHEN** a person goes back, also inside a loop
- **THEN** the earlier screen returns with its answers (TestScreenPreviousKeepsAnswers, TestScreenInLoopPrevious)

#### Scenario: failure
- **WHEN** an element fails without a fault path
- **THEN** the step's changes are undone and the failure is logged (TestScreenStepFailure, TestScreenFlowHTTPFailure)

### Requirement: Screens and answers
<!-- id: flow-45 -->
The server SHALL send only what the current screen shows, SHALL check every
visible answer and report all errors together, and SHALL treat typed text and
record values as plain text.

#### Scenario: errors together
- **WHEN** two answers are wrong
- **THEN** both errors come back, each with its field (TestScreenAnswersRefused)

#### Scenario: hidden fields
- **WHEN** a field is hidden
- **THEN** it isn't required and its value is empty (TestScreenAnswersHidden)

#### Scenario: text stays text
- **WHEN** a typed value or a record's name holds HTML or a merge field
- **THEN** the characters are shown as they are (TestScreenMergedTextIsLiteral, TestRichText)

#### Scenario: access
- **WHEN** the person can't read a record or field
- **THEN** no choice or lookup offers it (TestScreenChoiceAccess, TestScreenFlowHTTPLookup)

### Requirement: Saved runs
<!-- id: flow-46 -->
Record changes and the saved run SHALL commit in one transaction. A request
with an old revision SHALL change nothing and SHALL return the current screen.
A run SHALL be visible to its own user only.

#### Scenario: repeated request
- **WHEN** Next or a start arrives twice
- **THEN** the records are made once (TestScreenStepStaleRevision, TestScreenStepConcurrent, TestScreenStartRequestID)

#### Scenario: owner
- **WHEN** another user or an administrator asks for the run
- **THEN** it isn't found (TestScreenRunOwner)

#### Scenario: access changes
- **WHEN** a permission is removed between two screens
- **THEN** the next step uses today's permissions (TestScreenStepUsesCurrentAccess)

### Requirement: Pause and resume
<!-- id: flow-47 -->
A screen that allows it SHALL offer Pause, which keeps the answers without
checking them. A paused run SHALL stay listed until it finishes, is deleted or
expires after 90 days; a running one SHALL expire after 24 hours without
activity.

#### Scenario: pause and resume
- **WHEN** a person pauses with an invalid answer and resumes
- **THEN** the same screen returns with the same answers (TestScreenPauseResume)

#### Scenario: flow unavailable
- **WHEN** the flow was deactivated
- **THEN** Resume says so (TestScreenResumeUnavailable)

#### Scenario: cleanup
- **WHEN** a run passes its limit
- **THEN** it is deleted, or a resumed one returns to the paused list (TestInterviewsPrune)
