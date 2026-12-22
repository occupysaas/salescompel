# Plan 82 — Enterprise Territory Management: design

Status: 2026-12-19. Issue [#144](https://github.com/occupysaas/salescompel/issues/144),
[brief](../../paths/plan-82-territories.md). The decisions, with their
sources and gaps, are in the
[compatibility record](../../compat/plan-82-territories.md) (D82-01…15,
G82-01…18). This design was written by the contributor without a review by
the maintainer before the build; the pull request is that review.

## Intent

Larger sales teams divide accounts by territory, and a territory gives its
users access to its accounts. An org imported today keeps its territories as
stored files and enforces none, so its users see fewer records than in
Salesforce. After this plan, an org's territory model can be deployed or
built through the API, activated, and it then decides who reaches which
accounts, opportunities and contacts.

## Goals

- The Enterprise Territory Management objects (`Territory2Model`,
  `Territory2Type`, `Territory2`, the user and account associations and the
  assignment rule objects) through SOQL and the record APIs.
- Access through the territories of the one active model, in every read and
  write path, failing closed.
- Account assignment rules that run when an account is saved and on demand.
- The four territory metadata types through deploy, retrieve and
  destructive changes; the dry run; the load.
- A Setup page to see a model, activate or archive it, run its rules and
  assign users and accounts.

## Non-goals

- Forecasts by territory, opportunity territory assignment, leads in
  territories, territory planning and the original territory management.
- Creating and editing models, territories and rules in the app.
- A Manage Territories permission.

## Constraints

- Plan 34 evaluates access at query time with one predicate
  (`soql.SharingClause`) over ownership, a per-user closure of groups and
  subordinates, manual shares and owner rules. Nothing is stored per record.
- A missed path either hides records or leaks them (the brief's risk).
- Setup objects live in `sc_setup` with forced row-level security, are
  written by the runtime role and are seeded both by `internal/metadata` and
  by the migration for existing tenants (`TestCatalogSeedParity`).
- No org with the feature was available, so the design follows the public
  object and metadata references and marks what it assumes.

## Approaches

### Where territory access is decided

1. **Stored share rows.** Write an `AccountShare`-like row per account and
   territory. Every existing path would honor them without a change, but
   the rows must be rewritten when a territory's level, a parent or a model's
   state changes, and when an account moves between owners (which today
   deletes a record's shares). A missed rewrite leaves wrong access behind.
2. **Terms in the access predicate (chosen).** The predicate reads the
   account's assignments and the caller's territories directly. One place
   decides, nothing can go stale, and the cost is one indexed `EXISTS` per
   row, only for tenants with an active model.

The closure tables already hold, per user, the principals whose access the
user has. The rebuild adds the user's territories and every territory below
them (active model only), so the predicate's term is a join from the
account's assignments to those principals.

### Groups

Salesforce gives each territory two groups, and `AccountShare` rows name
them. `sc_setup.groups.related_id` has a foreign key to roles. The migration
renames it to `role_id`, adds `territory2_id` with its own foreign key and
keeps `related_id` as a generated column over both, so reads are unchanged
and both kinds of group go away with their owner.

### Rules

A rule item is rendered as SQL by the roll-up filter builder that Plan 76
uses for assignment rule criteria, so an item means what it means in a list
view. One query returns one boolean per item for each account; the boolean
filter is evaluated over them. The same code decides one saved account and
every account on demand, in batches. Rule-made assignments are reconciled
(added and removed); manual ones are left alone.

### Metadata

The four types' files reference each other by name, and a deploy lists them
in no useful order. Validation checks each file against the org and the
other files of the deploy; the files are stored as they are; one step at the
end of the deploy writes all of them to the tables in dependency order.

## Decisions

See the record. The two decisions the brief asked for:

- Access is checked separately, in the predicate (D82-04), not written to
  share rows.
- The first plan's rule criteria are comparisons on Account's own fields
  with a boolean filter (D82-09).

## Task 1: observation

Not possible: no authorized org has Enterprise Territory Management. The
record lists the public pages read instead and, per gap, what an org would
settle (G82-01 to G82-03, G82-18).

## Testing

- Access: private accounts, opportunities and contacts; users in a parent
  and a child territory and an outsider; levels Read, Edit and All; before
  activation and after archiving; what a non-admin reads of the territory
  objects.
- Object rules: every refusal of D82-03, D82-05 and D82-06.
- Rules: on save, after an edit that stops matching, on demand, inherited,
  and a rule that can't be evaluated.
- Metadata: one deploy with all four types, an update in place, bad
  references, destructive changes.
- Dry run and load: classification, natural keys, assignments as records.
- Migration: seed parity and an upgrade of an older database.
