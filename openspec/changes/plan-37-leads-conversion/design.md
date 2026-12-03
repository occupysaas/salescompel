# Design: plan-37-leads-conversion

The full design, decisions D37-01 to D37-09 and the review focus are in the
[implementation plan](../../../docs/superpowers/plans/2026-12-03-plan-37-leads-conversion.md).
The [compatibility record](../../../docs/compat/plan-37-leads-conversion.md) holds
the literal values and their evidence.

## Main choices

- One Go function in the records service converts a lead. Every entry point
  calls it, so the rules cannot differ between protocols.
- New and existing records are written through the records service, so
  Opportunity hooks, history, permissions and sharing apply.
- The lead is locked first. It and an existing account and contact use a lock that
  other writers' foreign keys do not conflict with.
- Links between the records, and the contact role, are system-written. Each names
  a record the conversion created, or one it checked for Edit access and locked.
  So the caller can convert a lead for another owner without any exception to the
  sharing checks.
- Existing accounts and contacts only gain values for empty fields.
- A converted lead is read-only for everyone.

## Boundary

Salesforce documents conversion only as the SOAP call `convertLead()`. The roadmap
places SOAP after the first release, so conversion uses a JSON candidate route
and the missing SOAP call is gap G37-01. A later adapter calls the same function.

## Validation and evidence

Focused Go, web and Node tests run locally. Acceptance and browser journeys run
only in GitHub Actions on the finished plan branch. No Salesforce org has been
observed for this plan, so no assumed value is presented as observed behavior.
