# Plan 82 — Enterprise Territory Management: sources, decisions and gaps

Status: 2026-12-19. Sources (Task 1), decisions, gaps and evidence of
[Plan 82](../superpowers/plans/2026-12-19-plan-82-territories.md).
Design: [spec](../superpowers/specs/2026-12-19-plan-82-territories-design.md).
Issue [#144](https://github.com/occupysaas/salescompel/issues/144).
Builds on [Plan 34](plan-34-sharing.md) (record ownership and sharing).

## Summary

SalesCompel has territory models, territory types, territories in a
hierarchy, user and account assignments and account assignment rules, as the
objects of Enterprise Territory Management (`Territory2…`). Users assigned to
a territory of the active model reach its accounts, and the accounts of the
territories below it, at the territory's access levels. The access predicate
of Plan 34 reads this at query time, so every read and write path applies it.

No authorized org with Enterprise Territory Management was available for this
plan (the brief's risk), so nothing here is `observed`. Every row is one of:

- `documented`: a public page states it (paraphrased; sources below).
- `design`: SalesCompel's own choice.
- `assumed`: inferred. A gap says what would settle it.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

## Sources (read 2026-12-19)

| Ref | Page | Used for |
| --- | --- | --- |
| S1 | Object Reference: [`Territory2`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-territory2.html), [`Territory2Model`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-territory2model.html), [`Territory2Type`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-territory2type.html) | Fields and their properties; the model's states; the note that users without setup rights see only the active model |
| S2 | Object Reference: [`UserTerritory2Association`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-userterritory2association.html), [`ObjectTerritory2Association`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-objectterritory2association.html) | Fields; `AssociationCause` values `Territory2Manual` and `Territory2AssignmentRule`; `ObjectId` names an Account (and a Lead from API 55.0) |
| S3 | Object Reference: [`ObjectTerritory2AssignmentRule`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-objectterritory2assignmentrule.html), [`ObjectTerritory2AssignmentRuleItem`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-objectterritory2assignmentruleitem.html), [`RuleTerritory2Association`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-ruleterritory2association.html) | Fields; active rules run when records are created and edited; an inherited rule also applies to the territories below |
| S4 | Object Reference: [`AccountShare`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-accountshare.html) | `RowCause` `Territory2AssociationManual` (an account assigned by hand) and `Territory` (through an assignment rule); such rows are read-only |
| S5 | Object Reference: [`Group`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-group.html) | Group types `Territory` and `TerritoryAndSubordinates`; `RelatedId` can name a `Territory2` |
| S6 | Metadata API Developer Guide: [`Territory2`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-territory2.html), [`Territory2Model`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-territory2model.html), [`Territory2Rule`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-territory2rule.html), [`Territory2Type`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-territory2type.html) | Folders and suffixes; fields; the operations of a rule item; a new model starts in Planning; a rule has up to 10 items |
| S7 | Salesforce Help: [Territory Hierarchy](https://help.salesforce.com/s/articleView?id=sales.tm2_territory_hierarchy.htm&language=en_US&type=5) | A model is activated and archived from its hierarchy; rules run for a territory or the whole model |

## Decisions

| ID | Topic | Decision | Basis |
| --- | --- | --- | --- |
| D82-01 | Objects | Eight setup objects with their own tables: `Territory2Model`, `Territory2Type`, `Territory2`, `UserTerritory2Association`, `ObjectTerritory2Association`, `ObjectTerritory2AssignmentRule`, `ObjectTerritory2AssignmentRuleItem`, `RuleTerritory2Association`. They are read with SOQL and written through the record APIs. Writing needs Manage Users or Modify All Data. | documented (S1–S3) for the fields; design for the permission (G82-09) |
| D82-02 | Defaults | A territory created without access levels gets Read on accounts and None on opportunities, cases and contacts. An account assignment without a cause is manual. A rule without an object type is for Account. | design (Salesforce requires these on create) |
| D82-03 | Model states | A model is Planning, Active or Archived. It goes from Planning to Active and from Active to Archived only, in the transaction that asks for it. One model is active at a time. An archived model and everything in it can't be changed. An active model can't be deleted. | documented (S1, S6) for the states; design for the transitions being immediate (G82-04) |
| D82-04 | Access | A user assigned to a territory of the active model reaches the accounts assigned to it and to every territory below it. Managers above an active member in the role hierarchy inherit that access (D34-24). Only ownership, the role hierarchy above the owner or Modify All permits manual shares and transfers (D34-04, D34-09). The territory the account is in gives the level: its account level (Read, Edit, or All, which also covers delete) and, for the account's opportunities and contacts, its opportunity and contact levels. The access predicate adds these terms to ownership, the role hierarchy, shares and rules, and only when a model is active. | documented (S1) for the levels; assumed for the hierarchy (G82-03) |
| D82-05 | Groups | Every territory owns a `Territory` group and a `TerritoryAndSubordinates` group. A user of the territory is in its `Territory` group and in the `TerritoryAndSubordinates` groups of it and the territories above it, so manual shares and sharing rules can name them. `Group.RelatedId` is the territory. | documented (S5); design for the membership, by analogy with role groups |
| D82-06 | Account assignments | `ObjectTerritory2Association.ObjectId` is a lookup to Account. Leads can't be assigned. An account is in a territory at most once. Deleting an account removes its assignments, and undelete does not bring them back, as for manual shares (D30-30). | documented (S2); design |
| D82-07 | AccountShare | `AccountShare` lists a computed, read-only row for every account of a territory in the active model: granted to the territory's group, with the territory's levels, `RowCause` `Territory2AssociationManual` or `Territory`. | documented (S4) |
| D82-08 | Rules on save | When an account is created or edited, the active rules of the active model run for it, at the end of the save. An active rule blocks deletion of a field it uses. A save logs and skips a broken rule, keeping placements in its target territories. With no active rules, a save removes stale rule placements. A data load runs no rules. | documented (S3) |
| D82-09 | What a rule run does | An account that meets a rule is assigned to the rule's territories, and to the territories below them when the association is inherited. A rule-made assignment that no rule gives any more is removed. Assignments made by hand are never touched. A rule without items places nothing. A rule item compares one of Account's own fields with `equals`, `notEqual`, `lessThan`, `greaterThan`, `lessOrEqual`, `greaterOrEqual`, `contains`, `notContain` or `startsWith`, with the meaning list view filters have (Plan 76, D76-14); `booleanFilter` combines the items. | documented (S3, S6) for the shape; design for the rest (G82-06) |
| D82-10 | Rules on demand | `POST candidate/territories/runRules` runs the active rules over every account in batches of 2,000, locking accounts in ID order before evaluation. Each batch commits separately. The final batch sets the model's `LastRunRulesEndDate`. | design |
| D82-11 | Who reads what | A user without Manage Users or View All Data reads only the active model and what belongs to it, and an account assignment only when they can read the account. The same users read a territory's groups only for the active model. Territory types are always readable. | documented (S1) |
| D82-12 | Metadata API | `Territory2Type`, `Territory2Model`, `Territory2` and `Territory2Rule` deploy into the tables, in dependency order whatever order the files come in. Components are named as the Metadata API names them (`Model`, `Model.Territory`, `Model.Rule`); `Model.*` in a manifest names all of a model's territories or rules. A new model starts in Planning; a deploy never changes a state. A rule declared active that can't be evaluated is stored inactive with a warning. The files are kept for retrieve. Destructive changes delete from the tables with the same refusals as the record APIs. | documented (S6) |
| D82-13 | Dry run | Territory metadata the deploy would apply is reported as supported. A rule that would be stored inactive is `territory-rule-inactive`. | the brief |
| D82-14 | Load | Models, types and territories in a load's input map to the target's by `DeveloperName` (a territory within its model) or are created; user and account assignments then load as records. Imported rule placements become manual so local rules cannot remove them. Assignment rules, their items and their territory links move as metadata. A load never activates a model. A territory whose model or type is not in the input is skipped (`territory-unmapped`). | design |
| D82-15 | App | Setup → Territories lists the models and one model's hierarchy, activates and archives a model, runs the rules, and assigns and removes a territory's users and accounts. | the brief |

### The brief's open decisions

- **Share rows or a separate check:** a separate check, at query time.
  Plan 34 stores no share per record: access is evaluated by one predicate
  that every path uses. Territory access adds terms to that predicate, so a
  change to a level, a hierarchy or a model's state needs no rows rewritten,
  and no path can miss it. `AccountShare` still shows the rows (D82-07).
- **Which rule criteria:** D82-09. Unsupported criteria include comma-separated values, multi-select picklists
  (`includes`, `excludes`), distance (`within`) and fields of related
  objects. Such a rule can't be activated.

## Gaps

| ID | Gap | Settles it |
| --- | --- | --- |
| G82-01 | Nothing was observed on an org. Error codes and messages of refused writes are SalesCompel's own. | an org with Enterprise Territory Management |
| G82-02 | The key prefixes of the eight objects are assumed (`0MA`, `0M5`, `0MI`, `0R0`, `0R1`, `0OH`, `0OL`, `0OK`). | a describe of each object on an org |
| G82-03 | That users of a parent territory reach the accounts of its child territories is assumed. The forecast manager (`ForecastUserId`) is stored and gives nothing. | the same org, with a two-level hierarchy |
| G82-04 | Activating and archiving finish at once; the in-between states (Activating, Archiving, …) and cloning a model don't exist. `IsCloneSource`, `IsRunningRules` and the other progress fields are absent. | none planned |
| G82-05 | Leads can't be assigned to territories. | a later plan |
| G82-06 | Rule items with commas in their values, on multi-select picklists, with `within`, or on fields of related objects can't be evaluated. `IsExcludedFromRealign` doesn't exist, so no account is exempt from the rules. | a later plan |
| G82-07 | Opportunities have no territory of their own (`Opportunity.Territory2Id`, filter-based assignment). A territory type's `Priority` is stored and unused. | a later plan; forecasts by territory need it |
| G82-08 | A territory's case access level is stored and unused: there is no Case object. | the Case plan |
| G82-09 | There is no Manage Territories permission. Manage Users or Modify All Data writes the territory objects. | none planned |
| G82-10 | Retrieve returns the file as it was deployed. A territory created or changed through the API or the app is not written back to its file, and `customFields` and `objectAccessLevels` stay in the file only. | a later plan |
| G82-11 | Territory metadata that a deploy stored before this plan stays stored only. Deploy it again to load it into the tables. | deploy again |
| G82-12 | The territory objects have no audit fields (`CreatedDate`, `LastModifiedDate`, `SystemModstamp`) and no `Language`. `RoleInTerritory2` is free text, and `IsActive` on a user assignment is always true. | none planned |
| G82-13 | A failed run leaves earlier batches committed. A bulk save still evaluates rules per account with up to four database queries each. No run was measured on a large tenant. | a measurement on a dedicated server |
| G82-14 | The rules run at the end of the save, after after-save flows, so a flow of that save doesn't see the new assignment. | none planned |
| G82-15 | The app doesn't create or edit models, territories or rules; that is done through the API or a deploy. It assigns an account by its exact name. | a later plan |
| G82-16 | The OpenAPI document describes `candidate/territories/runRules`. The eight objects are served by the record APIs but are not described object by object in it. | a later change |
| G82-17 | `AccountUserTerritory2View`, the history and feed objects of the model, and the original territory management (`Territory`, still `security-not-enforced` in the dry run) don't exist. | none planned |
| G82-18 | An account level of All covers delete. Whether Salesforce also lets such a user transfer the account was not observed; SalesCompel requires owner-level access for transfers and sharing. | an org |

## Evidence

- `internal/migration`: `TestCatalogSeedParity`, `TestSetupTablesForceRLS`.
- `internal/metadata`: `TestSetupObjectsMatchSpec`, `TestChildRelationshipDefaults`.
- `internal/platform`: `TestTerritoryAccess` (levels, the hierarchy, children,
  `AccountShare`, the group, who reads what, archiving),
  `TestTerritoryObjectRules` (the refusals of D82-03, D82-05 and D82-06),
  `TestTerritoryAssignmentRules` (on save, on demand, inherited rules),
  `TestTerritoryRoleInheritance`, `TestTerritoryRuleDependencies`,
  `TestTerritoryRunWaitsForAccountSave` and `TestTerritoryClosureRebuilds`.
- `internal/metadeploy`: `TestDeployTerritories` (deploy in any order, update
  in place, references, destructive changes).
- `internal/dryrun`: `TestTerritoryMetadataClassified`.
- `internal/load`: `TestLoadTerritories`.
- `web/test/territories.test.ts`.
