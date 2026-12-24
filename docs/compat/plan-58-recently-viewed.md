# Plan 58 — Recently viewed compatibility record

Closes G42-24 to G42-27 in the [Plan 42 record](plan-42-list-views-search.md).

## Reference review

Read on 2026-12-11 in a browser session, because developer.salesforce.com
refuses automated readers. Paraphrased; nothing is reproduced. Sources are in
[sources.yaml](sources.yaml) as `v1` to `v3`. The Plan 42 record holds the
earlier trial observations (D42-06) this plan builds on.

| # | Statement | Source |
|---|---|---|
| V1 | `LastViewedDate` is the date and time the current user last viewed or modified the record; null if never. | v1 |
| V2 | `LastReferencedDate` is the date and time the current user last viewed or modified the record, a record related to it, or a list view; null if never. | v1 |
| V3 | Both are read-only system fields found on most objects. A custom object has them only once it has a tab. | v1 |
| V4 | `RecentlyViewed` holds the records and list views the current user recently viewed or referenced. It supports describe, query and update. | v2 |
| V5 | It supports only certain objects, and those objects have the two date fields. Event, Task, Report and the article objects are not supported. | v2 |
| V6 | Its documented fields include `Name` (for a user, contact or lead, the first and last name together), `Type` (the object type), and person fields such as `FirstName`, `LastName`, `Email`, `Phone` and `Title`; more fields apply only when the record is a user (`Alias`, `IsActive`, `ProfileId`, `UserRoleId`), plus `Language` and `NetworkId`. | v2 |
| V7 | A record counts as viewed when the user sees its details, not when it appears in a list with other records. | v2 |
| V8 | The data is cut back periodically to 200 records and 200 list views, and kept for 90 days. | v2 |
| V9 | The documented queries filter on `LastViewedDate != null` or on `Type IN (...)` and order by `LastViewedDate DESC`. | v2 |
| V10 | `GET /services/data/vXX.X/sobjects/{sObject}/listviews/recent` returns the recently used list views of that object type. It takes no parameters. The body has the shape of the list view collection: `done`, `listviews`, `nextRecordsUrl`, `size`, `sobjectType`. | v3 |

Plan 42 observed in a trial org that a user's own newly created records
appear in the recent items without `FOR VIEW` (D42-06).

## Decisions

| ID | Decision |
|---|---|
| D58-01 | The objects that carry the two dates are the searchable record objects: the ones `GET recent` already serves, including every custom object (V3, V5). Custom object tabs don't exist here, so every custom object counts as having one. |
| D58-02 | Both fields are datetime, nillable, filterable and sortable, and can't be created or updated. They have no field-level security, like the audit fields. They appear in describe, SOQL and REST retrieve. |
| D58-03 | Creating or updating a record through the API records a view for the running user (V1, and the Plan 42 observation). A data load records none: its rows are the source's, not the loading user's work. |
| D58-04 | `LastReferencedDate` equals `LastViewedDate`. Viewing a record doesn't mark its related records as referenced (gap G58-01), so the two never differ. |
| D58-05 | `RecentlyViewed` is a read-only object served by SOQL and describe. Each row is a record the running user viewed and can still read: the user needs read access to the object and its Name field, and the record's sharing is checked as for any query. Fields: `Id`, `Name`, `Type`, `LastViewedDate`, `LastReferencedDate`, and `FirstName`, `LastName`, `Email`, `Phone`, `Title` where the record's object has a field of that name the user can read. Every API user can read it. |
| D58-06 | `GET sobjects/{object}/listviews/recent` returns the list views the caller opened, newest first, in the collection shape (V10). A list view is opened by its `describe`, `results` or candidate `soql` resource; reading the collection or one entry doesn't count. At most 200 are kept per user and object, the limit the recent records already use (V8). |
| D58-07 | Nothing is stored on the records. The dates and `RecentlyViewed` read `sc_ui.recent_views`; the catalog adds the fields and the object when it loads. The only new table is `sc_ui.recent_list_views`. |
| D58-08 | The existing limits stay: 200 recent records per user and object, pruned on write. The 90-day retention (V8) is not applied (gap G58-05). |
| D58-09 | The app already reads the same store: the Recently Viewed list views and the search box's recent items. It now also shows records the user just created or edited. No app code changes. |
| D58-10 | A write records its view without a lock that lasts to the end of the transaction. `FOR VIEW` serializes per user and object to keep the cap exact; a write transaction can touch several objects in any order, so the same lock there could deadlock two requests from one user. The write's prune skips rows another transaction is pruning, so the cap of 200 can be passed for a moment. |

## Gaps

| # | Gap | What would settle it |
|---|---|---|
| G58-01 | Viewing a record doesn't set `LastReferencedDate` on related records, and `FOR REFERENCE` is not parsed (D58-04) | A later plan |
| G58-02 | `RecentlyViewed` has no list view rows, no update, and none of the user-only fields (`Alias`, `IsActive`, `ProfileId`, `UserRoleId`, `Language`, `NetworkId`, `NameOrAlias`); User records aren't listed | A later plan |
| G58-03 | Whether a bulk or collection write counts as a view for each row is assumed (D58-03) | Observe on an authorized org |
| G58-04 | Which resources count as using a list view is assumed (D58-06) | Observe on an authorized org |
| G58-05 | Recent data is not removed after 90 days (D58-08) | A housekeeping job |
| G58-06 | Search suggestions and scope order (G42-19) stay out of scope | Plan 42 follow-up |

## Operator guide

Nothing to configure. After migration 30 (`0030_recently_viewed.sql`), `listviews/recent` starts empty and
fills as users open list views. The dates and `RecentlyViewed` reflect views
already recorded since Plan 42.

## Evidence

- [recently_viewed_test.go](../../internal/platform/recently_viewed_test.go) — `TestCreateAndUpdateRecordViews`, `TestLastViewedDateFields`, `TestRecentlyViewedObject`, `TestRecentListViews`.
- [recent_test.go](../../internal/platform/recent_test.go) — the Plan 42 `FOR VIEW` tests, which now start from an empty list because creating a record views it.
- Acceptance: the `search/*` steps ([candidate-search.ts](../../compat/clients/node/src/candidate-search.ts)) also check the dates, `RecentlyViewed` and `listviews/recent`. CI only.
