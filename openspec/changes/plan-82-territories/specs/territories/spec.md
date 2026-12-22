# Spec: territories

## ADDED Requirements

### Requirement: Territory objects

The system SHALL serve `Territory2Model`, `Territory2Type`, `Territory2`, `UserTerritory2Association`, `ObjectTerritory2Association`, `ObjectTerritory2AssignmentRule`, `ObjectTerritory2AssignmentRuleItem` and `RuleTerritory2Association` through SOQL and the record APIs. Writing them SHALL need Manage Users or Modify All Data. A model SHALL be Planning, Active or Archived, SHALL go from Planning to Active and from Active to Archived only, and at most one model SHALL be active. An archived model and what belongs to it SHALL NOT change. A user without Manage Users or View All Data SHALL read only the active model and what belongs to it, and an account assignment only for an account they can read.

#### Scenario: a second active model

- **WHEN** one model is active and another is set to Active
- **THEN** the write is refused with `INVALID_OPERATION` and the first model stays active.

### Requirement: Access through territories

A user assigned to a territory of the active model SHALL reach every account assigned to that territory or to a territory below it, at the account's territory's account access level: Read, Edit, or All, which also allows delete. Role managers SHALL inherit this access from active users. Territory access alone SHALL NOT grant permission to share or transfer an account. They SHALL reach the account's opportunities and contacts at that territory's opportunity and contact levels. This SHALL hold on every read and write path. Territories of a model that is not active SHALL give no access. `AccountShare` SHALL list a read-only row for each account of a territory in the active model, granted to the territory's group.

#### Scenario: a parent and a child territory

- **WHEN** accounts are private, a manager is assigned to West (Read) and a rep to its child California (Edit), and one account is assigned to each
- **THEN** the manager reads both accounts and can edit only California's, the rep reads and edits only California's, and a user in neither territory reads none.

#### Scenario: archiving

- **WHEN** the active model is archived
- **THEN** its territories give no access from that moment.

### Requirement: Account assignment rules

The active rules of the active model SHALL run for an account when it is created or edited outside a data load, and for every account on `POST candidate/territories/runRules`. An account that meets a rule SHALL be assigned to the rule's territories, and to the territories below them when the rule is inherited there. A rule-made assignment that no rule gives any more SHALL be removed; assignments made by hand SHALL stay. A rule that can't be evaluated SHALL NOT be active.

#### Scenario: an account stops matching

- **WHEN** a rule places accounts with `BillingState` CA in California, and an assigned account's state is changed to TX
- **THEN** the account is no longer assigned to California, and California's users no longer reach it through the territory.

### Requirement: Territory metadata and data

A deploy SHALL write `Territory2Type`, `Territory2Model`, `Territory2` and `Territory2Rule` components to the territory objects whatever order the files come in, SHALL leave a new model in Planning, and SHALL store a rule that is declared active but can't be evaluated as inactive, with a warning. The dry run SHALL report applied territory metadata as supported and such a rule as `territory-rule-inactive`. A load SHALL map models, types and territories by `DeveloperName` or create them, SHALL load user assignments and preserve imported account placements as manual assignments, and SHALL NOT activate a model.

#### Scenario: deploy, then load

- **WHEN** an org's territory metadata is deployed and its data is then loaded
- **THEN** the load's territories match the deployed ones by name, the user and account assignments point at them, and the model is in Planning until an admin activates it.
