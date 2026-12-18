# Spec: assignment-rules

## ADDED Requirements

### Requirement: Store Lead assignment rules and activate only what runs

`AssignmentRules` SHALL deploy, retrieve and delete through the Metadata API. A deployed `Lead.assignmentRules` file SHALL replace Lead's rules, and a rule whose name matches an existing one in any case SHALL keep its ID. At most one Lead rule SHALL be active. A declared-active rule SHALL become active only when the support check passes; otherwise every rule SHALL be stored inactive and the deploy SHALL succeed with a `Warning` naming each reason and entry. A retrieve SHALL return the stored bytes with each rule's `<active>` set to its real state. An upgrade SHALL store every existing Lead rule inactive and leave other objects' files untouched.

#### Scenario: a rule that can't run never shows active

- **WHEN** a Lead rule declared active, whose entry 2 assigns to a queue, is deployed
- **THEN** the deploy succeeds with a `Warning` naming `queue-unsupported` and entry 2, and the table, `SELECT Active FROM AssignmentRule`, Setup and a retrieve (`<active>false</active>`) all report the rule inactive.

#### Scenario: upgrade of a stored file

- **WHEN** a tenant with a stored Lead file and a stored Case file is upgraded
- **THEN** the Lead rules are stored inactive with their declared state kept, the Case file is untouched, and the `AssignmentRule` catalog rows equal a new tenant's.

### Requirement: Evaluate the rule after the after triggers

When a Lead is created or updated with a rule chosen, the rule SHALL be evaluated after the after triggers. Its entries SHALL be tried in order and the first match SHALL decide the owner; with no match the owner SHALL stay. The owner change SHALL be a system-mode resave of `OwnerId` that the creator's access rights do not refuse. An assignee who is not an active user with Read on Lead SHALL fail the write, and nothing SHALL be stored. One tenant's rules SHALL never run for another tenant.

#### Scenario: the creator can't transfer leads

- **WHEN** a user who may create Leads but not transfer them creates a Lead that matches an entry assigning to user A
- **THEN** the Lead is stored with owner A.

#### Scenario: inactive assignee

- **WHEN** the matching entry's user has been deactivated after the rule was activated, and a matching Lead is created
- **THEN** the create fails with `INVALID_CROSS_REFERENCE_KEY` on `OwnerId` and no Lead is stored.

#### Scenario: tenant isolation

- **WHEN** tenant T2 has an active Lead rule and tenant T1 has none, and T1 creates a Lead
- **THEN** T1's Lead keeps its owner.

### Requirement: The header and Bulk API 2.0 choose the rule

Every REST-family write SHALL read `Sforce-Auto-Assign` once per request: absent or `TRUE` (any case) SHALL run the active Lead rule, `FALSE` SHALL run none, and any other value SHALL name the tenant's active Lead `AssignmentRule`. A value that names no Lead rule of the tenant, or an inactive one, SHALL fail each Lead write with 400 `INVALID_CROSS_REFERENCE_KEY`; other objects SHALL ignore the header. A Bulk API 2.0 job's `assignmentRuleId` SHALL be validated at job creation, SHALL name the active Lead rule, and SHALL apply to every row of Lead `insert` and `upsert` jobs; a row whose rule is no longer active SHALL fail with the header's error.

#### Scenario: REST create without the header

- **WHEN** a client creates a matching Lead through REST without `Sforce-Auto-Assign`
- **THEN** the active rule assigns the Lead.

#### Scenario: another tenant's rule ID

- **WHEN** tenant T1 creates a Lead with T2's rule ID in `Sforce-Auto-Assign`
- **THEN** the response is 400 `INVALID_CROSS_REFERENCE_KEY`, while an Account create with the same header succeeds.

#### Scenario: Bulk across chunks

- **WHEN** a Lead insert job of 401 rows carries a valid `assignmentRuleId`
- **THEN** every row is assigned.

#### Scenario: invalid Bulk rule ID

- **WHEN** a Bulk ingest job is created with an unknown `assignmentRuleId`
- **THEN** the response is 400 `INVALIDJOB`, "InvalidJob : Invalid assignment rule id: <value>".

### Requirement: The app's assign checkbox

The app SHALL send `Sforce-Auto-Assign: FALSE` on every write, and `TRUE` only from a Lead form whose "Run the active assignment rule on save" box (locale key `record.assignRule`) is checked. The Lead create and edit forms SHALL show the box when an active Lead rule exists and the user's Lead layout does not hide it, starting at the layout's default or unchecked. Setup SHALL list, show, activate and deactivate Lead rules for users with Modify All Data, and SHALL refuse an activation the support check refuses.

#### Scenario: unchecked box and Sales Path

- **WHEN** a user creates a matching Lead with the box unchecked, or changes its status from the Sales Path
- **THEN** the owner does not change.

#### Scenario: activation refused in Setup

- **WHEN** an administrator activates a rule with a queue entry through `candidate/assignmentRules`
- **THEN** the response is 409 `ASSIGNMENT_RULE_NOT_SUPPORTED` with the report, and the rule stays inactive.

### Requirement: Dry run reports what runs

The dry run SHALL check a Lead file with the support check, without users: an active rule that runs SHALL be the applied `Info` item, one refused for other reasons SHALL be `automation-inactive` (Blocker) naming its first reasons, and one refused only because users are missing in the target SHALL be `assignment-users-missing` (Warning). An entry with a template SHALL add `assignment-email-not-sent` (Warning). Case files SHALL be reported as before.

#### Scenario: an active rule with a queue entry

- **WHEN** a bundle holds a Lead file whose active rule assigns to a queue
- **THEN** the dry run reports `automation-inactive` and its message names the queue.
