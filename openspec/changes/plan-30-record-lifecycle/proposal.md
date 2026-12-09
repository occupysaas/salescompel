# Record lifecycle

## Why

Salesforce clients assume every record carries its history, that a delete can be undone for a while, and that an integration can ask what changed or was deleted since yesterday. SalesCompel deletes for good, has audit fields on few objects and none of the change-tracking calls. Plans 32, 45 and 46 wait on this.

## What Changes

Audit fields and `IsDeleted` on every record object; a twin bin table per record table so deletes can be undone for 15 days; `queryAll`; `updated` and `deleted` on sObjects; a partner SOAP endpoint with `undelete`, `emptyRecycleBin`, `getDeleted` and `getUpdated`; `/limits` and `Sforce-Limit-Info`; conditional request headers with `ETag`; a Recycle Bin page. Account delete now cascades Contacts and Opportunities into the bin.

## Impact

A forward-only migration (audit columns and backfill, `sc_bin` tables, `sc_setup.api_usage`, catalog rows), a schema helper that applies every DDL change to both tables, new routes and a new SOAP endpoint, a web page, `salescompel recyclebin purge` and the `SALESCOMPEL_DAILY_API_REQUESTS` setting of `salescompel org set`. Limit enforcement, field history, `merge`, hard delete and setting audit fields on create are outside this change. The [compatibility record](../../../docs/compat/plan-30-record-lifecycle.md) gives the observation of the trial org, decisions D30-01 to D30-38 and gaps G30-01 to G30-37.
