# Tasks: plan-37-leads-conversion

[Implementation plan](../../../docs/superpowers/plans/2026-12-04-plan-37-leads-conversion.md)

- [x] 1. Observation and compatibility record. Record D37-01–08, G37-01–14 and pending changelog review. Publish the OpenSpec change.
- [x] 2. Catalog, storage, permissions, layout and migration. Seed and upgrade tenants using D37-01–04. Expose Lead, LeadStatus and Convert Leads.
- [x] 3. Lead write hook. Protect conversion fields, permit ordinary status assignment, refuse converted-lead updates and preserve normal delete access.
- [x] 4. Conversion service. Implement caller-scoped locking, access checks, mapping, reuse, role creation and rollback using D37-05–08.
- [x] 5. Convert route and OpenAPI. Expose the strict single-record request, result and errors with candidate provenance.
- [x] 6. Web app. Activate Leads, add the localized permission-aware path, Convert page and linked results.
- [x] 7. Black-box acceptance. Register admin and Standard User conversion/readback, Read Only denial, converted update refusal and the browser journey for CI.
- [x] 8. Documentation and coordination. Record shipped behavior, evidence and gaps. Update README, navigation inventory, Plan 41 brief and this checklist.
