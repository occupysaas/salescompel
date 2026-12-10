# Plan 46 — Reconciliation and export

## Summary

Plan 46 defines how an operator checks a completed load against its source or checks an export against the tenant that produced it. The compatibility decisions below come from the [reviewed design](../superpowers/specs/2026-12-10-plan-46-reconciliation-export-design.md). The export inventory and implementation evidence are pending.

## Decisions

| # | Decision |
| --- | --- |
| D46-01 | Reconcile re-derives each expected record from the load's rules; it does not trust the load's counts. |
| D46-02 | Two modes: load check (needs a complete load run of the same input) and export check (input's source org is the tenant's own org ID). Anything else exits 5. |
| D46-03 | Changes made after the load or export are explained, listed separately, and don't fail the reconcile; a purged record does. |
| D46-04 | Derived values are compared with the source; a missing child explains a difference, nothing else does. |
| D46-05 | Users are checked by mapping in a load check, by value in an export check. |
| D46-06 | Export needs a user with `ViewAllData`; the default is the first active System Administrator. |
| D46-07 | Export leaves out recycle-bin rows and load provenance (gaps), and never includes credentials. |
| D46-08 | Exit codes 0, 4, 5, 3, 1; reports never contain values. |
| D46-09 | No migration and no new endpoints. |
| D46-10 | Reconcile takes `--metadata` and `--run`, since the load's input hash depends on paths; a load check always wins over an export check. |
| D46-11 | A record in the recycle bin is explained (`deleted-after-load` / `deleted-after-export`); a purged one is not. |
| D46-12 | The export check uses `SystemModstamp` to tell records added after the export; its false-pass case is a gap. |
| D46-13 | The reverse pass ignores users, natural-key objects and aliases. |
| D46-14 | In-process export, maintainer's choice. Run `extract.Run` through the platform HTTP handler so export uses the served permission checks. |

## Gaps

| # | Gap | Operator consequence or follow-up |
| --- | --- | --- |
| G46-01 | On 2026-12-10 the Winter ’27 release-note index had no heading matching Data Export or audit fields. The revision log returned a CSS error, so changes since Plan 45 could not be verified. | Review the [Salesforce release-note changes](https://help.salesforce.com/s/articleView?id=release-notes.rn_change_log.htm&language=en_US&release=264&type=5) for both topics. |
| G46-02 | Export omits recycle-bin rows. | Only live rows can be restored from the bundle. |
| G46-03 | Export omits load provenance. | Earlier load runs and their source ID mappings do not travel with the bundle. |
| G46-04 | Reconcile does not compare permissions, sharing or reports. | Its verdict covers record and file reconciliation. |
| G46-05 | Reconcile offers no repair. | The operator investigates unexplained differences using the report. |
| G46-06 | A record missed during export and edited afterwards can pass the export check because its `SystemModstamp` qualifies it as `changed-after-export`. | Export from a quiet tenant. |
| G46-07 | Equal tenant names produce equal org IDs across servers. | Source-org keys in the ID map can collide. A matching complete load takes precedence over an export check. |

## What a SalesCompel export contains

Task 8 will compare the bundle with the tenant loaded from the Plan 45 fixture, by object and metadata type.

## Evidence

Pending candidate observations and verification results.
