# Design: leads and conversion

## Catalog and permissions

Follow OpportunityStage for queryable, read-only status metadata. Use D37-01
through D37-04 for status order, field metadata, picklists and grants. Use the
same seeds for new tenants and the upgrade migration (0015_leads.sql, number
rechecked at merge). Add PermissionsConvertLeads to storage, policy, describe
and setup. Include default page and compact layouts and an All Open Leads view
filtered by IsConverted=false. Stored sharing level Edit represents the
reference ReadEditTransfer.

## Transaction boundary

The web app and API share one conversion service. Accept leadId from the
route, required convertedStatus, optional accountId, contactId, opportunityName
and ownerId, plus doNotCreateOpportunity and overwriteLeadSource. Validate
inputs and lock the lead within the caller's transaction. Apply record and
object access before using targets. A supplied owner must be an active user
and satisfy normal owner-change rules. New records default to caller ownership.

Read source values with caller field visibility. Build new records from D37-06
and D37-07, filtering mapped fields by destination field security. Use ordinary
record creation and tracked-field history. Require Read on an existing account
and Edit on an existing contact belonging to it. Preserve the account's blank
fields too. Only overwrite the contact's LeadSource when requested. Without a
contactId create a contact. Use AccountSource and Opportunity.ContactId when
their respective catalogs contain them. Create the primary contact role even
when the opportunity has a direct contact reference.

Set the conversion fields and Status together as the final internal write.
A late validation, permission or write failure rolls back every change.
The Lead write hook rejects ordinary writes to conversion fields and updates
to converted leads. Delete uses ordinary delete access. A second converter
waiting for the lock sees the committed conversion and receives the D37-05
error. The public error omits the related contact's name and conversion date.

## Web and verification

Use metadata for the status path and Plan 36 lookup pickers for existing
records. Gate page actions by permission and conversion state. Cover service
rollback, sharing, missing grants, field security and retries in focused tests.
Task 3 may set conversion state through the test owner connection for hook
fixtures. Task 4 exercises the internal conversion write through the service.
Role-based JSforce readback and the browser conversion journey run in CI.

[Reference values and limitations](../../../docs/compat/plan-37-leads-conversion.md)
