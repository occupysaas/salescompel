# Spec: opportunities

## Purpose

Track deals with a Salesforce-compatible Opportunity subset, fixed stages,
contact roles, stage history and a metadata-driven sales path. Literal values
and evidence classifications are defined by the
[D38 record](../../../../../docs/compat/plan-38-opportunities.md); assumptions
remain assumptions until confirmed. The approved Plan 38 design is binding.

## ADDED Requirements

### Requirement: Opportunity catalog and upgrade
<!-- id: opp-01 -->
Every tenant SHALL have Opportunity (prefix `006`) with D38-02's fields,
D38-03's picklists and D38-01's stages. Name, CloseDate and StageName SHALL
be required; AccountId SHALL be optional. Opportunity SHALL support REST,
SOQL, Composite, Collections, upsert, describe and the application. A
forward-only migration SHALL seed existing tenants, grants and layouts with
forced tenant RLS while preserving Account and Contact access.

#### Scenario: existing tenant upgrade
- **WHEN** a pre-plan tenant is upgraded
- **THEN** its Opportunity catalog, stages, seeded-profile grants and layout match a new tenant
- **AND** its existing Account and Contact access is unchanged

### Requirement: Stage metadata and derived values
<!-- id: opp-02 -->
OpportunityStage SHALL expose D38-01 through read-only query/describe,
including ApiName, MasterLabel, SortOrder, IsActive, DefaultProbability,
IsClosed, IsWon and ForecastCategoryName. Every Opportunity write SHALL
validate its stage and derive the three stage-controlled fields. Create or
an actual stage change SHALL fill Probability from the stage unless the
same request supplies Probability. Later explicit Probability edits SHALL
be allowed. Invalid stages and derived-field writes SHALL use D38-05.

#### Scenario: probability override
- **WHEN** one request changes StageName and explicitly supplies Probability
- **THEN** the supplied Probability is preserved

#### Scenario: same stage submitted
- **WHEN** an update repeats StageName and changes no tracked field
- **THEN** Probability is preserved and no history row is added

### Requirement: Transactional history
<!-- id: opp-03 -->
The records service SHALL create one OpportunityHistory snapshot on create
and on changes to StageName, Amount, Probability, CloseDate or derived
ForecastCategoryName, using D38-06's values and category encoding. Snapshots
SHALL record the actor/time in the same transaction. Nontracked/no-op writes
SHALL add no row. Clients SHALL be unable to insert, update or delete history.
Reads SHALL require parent Opportunity access and the corresponding parent
field read permissions, including Amount.

#### Scenario: rolled-back write
- **WHEN** a record write fails or its enclosing atomic operation rolls back
- **THEN** no history from that write remains

#### Scenario: field hidden from caller
- **WHEN** a caller lacks read permission on Opportunity.Amount
- **THEN** OpportunityHistory and the Stage History list do not reveal Amount

### Requirement: Opportunity contact roles
<!-- id: opp-04 -->
OpportunityContactRole SHALL link required OpportunityId and ContactId with
D38-03's Role values and IsPrimary. Saving a primary SHALL clear every other
primary for that opportunity in the same transaction. Reads SHALL follow
Opportunity access; writes SHALL require Edit on Opportunity and Read on
Contact. Opportunity or Contact deletion SHALL cascade its contact roles.

#### Scenario: new primary
- **WHEN** a second contact role is saved as primary
- **THEN** only that role is primary after commit

### Requirement: Sharing and implicit account read
<!-- id: opp-05 -->
Opportunity SHALL have independent None/Read/Edit OWD, initially D38-04.
AccountShare opportunity levels, account-owner role levels and account
owner-rule levels SHALL grant Opportunity Read/Edit as applicable. Legacy
NULL opportunity levels SHALL mean None. New owner-rule levels SHALL default
to None; AccountShare inserts SHALL follow D38-07. Owner/hierarchy/shares/rules
SHALL grant implicit Account read to Opportunity readers. OpportunityShare
SHALL be available at None/Read OWD for manual sharing. All API/query paths
SHALL enforce the same access; Delete SHALL require owner-level access.

#### Scenario: read-only account share
- **WHEN** a user reaches an Opportunity only through a Read account share
- **THEN** the user can read it and its permitted history fields
- **AND** cannot edit its stage, add contact roles or use path actions

### Requirement: Parent deletion boundary
<!-- id: opp-06 -->
Account deletion SHALL fail with D38-05 while an Opportunity references it,
as the intentional G38-02 divergence pending Plan 30. Opportunity deletion
SHALL remove contact roles, history and its manual shares without writing a
history snapshot for deletion.

### Requirement: Sales path and related lists
<!-- id: opp-07 -->
The Opportunities tab SHALL show a real object list. Opportunity record pages
SHALL show a path reading OpportunityStage/describe, with completed/current/
future states. Mark Stage as Complete SHALL advance to the next open stage;
selecting a stage SHALL offer Mark as Current Stage. Closed SHALL prompt
for Won/Lost and save the corresponding closed stage. Unauthorized actions
SHALL be absent. The path SHALL be localized, keyboard-usable and accessible
to screen readers, and SHALL remain outside stored layout JSON.

Opportunity's seeded layout SHALL include its business fields, Contact Roles
and newest-first read-only Stage History. Account SHALL show Opportunities;
Contact SHALL show Opportunity Contact Roles.

### Requirement: Public-client acceptance
<!-- id: opp-08 -->
CI acceptance SHALL exercise unmodified JSforce, simple-salesforce and CLI
creation/describe/stage/history/contact-role behavior, history-write refusal
and role/account-share access. English and Hebrew browser journeys SHALL
exercise the path and closing flow. Acceptance SHALL run only in CI; report
totals remain deferred to Plan 43.
