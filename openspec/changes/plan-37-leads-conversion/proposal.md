# Change: plan-37-leads-conversion

## Why

Sales teams need to qualify prospects and carry their details into an account,
contact and optional deal without re-entering data.

## What Changes

Add a searchable Lead, read-only LeadStatus and an atomic single-lead
conversion. Expose conversion through a candidate REST action and a localized
web page. Support new and upgraded tenants with the same metadata and grants.

## Capabilities

The new leads capability uses standard record, query, search, reporting and
sharing services. It extends the application shell with a Leads tab and status
path. Assignment rules, auto-response, web-to-lead, person accounts and
campaign influence remain outside this plan. The compatibility record tracks
the ten narrower conversion and metadata gaps.

## Impact

Changes touch the catalog, seed and upgrade migration, system permissions,
records service, OpenAPI, web app, locale catalogs and acceptance clients.
The approved design supplies the scope. The compatibility decisions govern
where the capture changed a default.

[Design](../../../docs/superpowers/specs/2026-12-04-plan-37-leads-conversion-design.md) · [Compatibility record](../../../docs/compat/plan-37-leads-conversion.md)
