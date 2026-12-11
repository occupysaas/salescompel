# Recently viewed

## Why

Plan 42 records a view only when a query uses `FOR VIEW`, and serves `GET recent`. Clients and the app expect more: a record the user just created should be recent, records should have `LastViewedDate`, and `RecentlyViewed` and `listviews/recent` should exist (G42-24 to G42-27).

## What Changes

Record a view when a user creates or updates a record. Serve `LastViewedDate` and `LastReferencedDate` on searchable objects in describe, SOQL and REST. Serve the `RecentlyViewed` object through SOQL, scoped to the running user and to records they can still read. Serve `GET sobjects/{object}/listviews/recent` and record list view use.

## Impact

One new table, `sc_ui.recent_list_views`. The dates and `RecentlyViewed` are read from the existing recent-view store and added to the catalog when it loads, so no record table changes. Every create and update writes one recent-view row. The public reference review, decisions and gaps are in the [compatibility record](../../../docs/compat/plan-58-recently-viewed.md).
