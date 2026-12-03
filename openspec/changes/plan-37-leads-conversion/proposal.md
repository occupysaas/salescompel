# Change: plan-37-leads-conversion

## Why

SalesCompel can track accounts, contacts and deals, but not the prospects that
become them. Plan 41 (campaigns) also needs Lead. The
[implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-37-leads-conversion.md)
defines the scope and design; this package restates its requirements.

## What Changes

- Add Lead, read-only LeadStatus and LeadShare for new and existing tenants.
- Add `Contact.LeadSource`, `Contact.Fax`, `Account.Rating` and
  `Account.AccountSource`, which the documented conversion mapping needs.
- Add the Convert Leads permission.
- Add the Public Read/Write/Transfer organization-wide default, for Lead only.
- Convert a lead into an Account, a Contact and optionally an Opportunity in
  one transaction, and make the converted lead read-only.
- Expose conversion through a JSON candidate route, used by the app.
- Activate the Leads tab and add a convert dialog.

## Capabilities

### New Capabilities

- `leads`: lead records, statuses, sharing and conversion.

### Modified Capabilities

- Permissions: Convert Leads on Profile and PermissionSet.
- Sharing: Lead default, LeadShare and the transfer rule.
- Application shell: Leads navigation and the convert action.

## Impact

Catalog, records service, SOQL sharing, layout seeds, operator sharing CLI,
HTTP API, public OpenAPI, Vue application, locale catalogs and compatibility
clients. One forward-only migration takes its number at merge.

SOAP (roadmap §5, item 7), queues, assignment rules, person accounts, campaigns, activities, lead merge,
duplicate rules, custom field mapping and record types are outside this change.
