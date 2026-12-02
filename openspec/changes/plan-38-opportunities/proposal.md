# Change: plan-38-opportunities

## Why

SalesCompel has Accounts and Contacts but cannot yet track a deal. Opportunity
unblocks lead conversion, products, campaign attribution and reporting totals.
The approved [design](../../../docs/superpowers/specs/2026-12-02-plan-38-opportunities-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-02-plan-38-opportunities.md)
define the scope; this package restates their requirements.

## What Changes

- Add Opportunity, read-only OpportunityStage, OpportunityContactRole and
  system-written OpportunityHistory for new and existing tenants.
- Derive stage flags/category, default probability on stage change, write
  transactional history and enforce one primary contact role.
- Enforce Opportunity sharing, including the opportunity levels already
  stored by Plan 34, and implicit Account read access.
- Activate the Opportunities tab, add a sales path and close dialog, seed
  an Opportunity layout and add the Account/Contact related lists.
- Add public-client and browser acceptance journeys, run in CI only.

## Capabilities

### New Capabilities

- `opportunities`: deal records, fixed stages, contact roles, stage history
  and sales path.

### Modified Capabilities

- Sharing: Opportunity OWD, AccountShare and role/rule opportunity levels.
- Application shell: Opportunity navigation, record path and related lists.

## Impact

Catalog, records service, SOQL sharing, layout seeds, operator sharing CLI,
public OpenAPI, Vue application, locale catalogs and compatibility clients.
One forward-only migration takes its number at merge and upgrades existing
tenants with forced tenant RLS and unchanged Account/Contact access.

Values and provenance live in the [D38/G38 record](../../../docs/compat/plan-38-opportunities.md).
No authenticated trial observation is available. Task 1 supplies documentation
and explicit assumptions; it does not establish implemented behavior.
Forecasting, multi-currency, editable stages, record types, products, general
field history, teams and territories are outside this change.
