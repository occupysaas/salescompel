# Plan 84 observation, 2026-12-22 (reference trial org, API v65.0)

Raw REST through the sf CLI used as an HTTP client. Records named `P84 ...`,
created and deleted by this run. No tokens or org secrets are kept here.
Times are UTC. DELETE needed `--body '{}'` with the CLI; that is a client quirk.

## 1. Delete an Account with a Contact and an Opportunity
- `DELETE /sobjects/Account/001i800000EeitWAAR` -> 204 at 05:27:04.
- `GET /sobjects/{Account,Contact,Opportunity}/deleted/?start=2026-12-22T04:57:00Z&end=2026-12-22T05:32:00Z`:
  each lists exactly one record, all with `deletedDate` `2026-12-22T05:27:04.000+0000`
  (the Account, its Contact `003i80000075gnOAAQ`, its Opportunity `006i8000003nZPWAA2`).
  `earliestDateAvailable` `2026-11-27T21:30:00.000+0000`; `latestDateCovered`
  `2026-12-21T14:00:00.000+0000` (it lagged the request by about 15 hours).
  An earlier request made in the same second as the delete, with a window ending 5 minutes ahead, listed nothing.
- `queryAll ... WHERE LastName='P84 VictimContact'` -> `IsDeleted: true`,
  `SystemModstamp` `2026-12-22T05:27:04.000+0000` (before the delete it was `05:26:38`).

## 2. Merge
- `POST /sobjects/Account/<id>/merge` -> 404 `NOT_FOUND`. Describe says Account `mergeable: true`.
- Tooling `executeAnonymous` -> 403 `Apex compilation not enabled for this organization`.
- Not observed.

## 3. Undelete
- `POST /composite` with a subrequest `.../sobjects/Account/<id>/undelete` -> 404 `NOT_FOUND`.
  Describe says Account `undeletable: true`. Not observed.

## 4. Opportunity stage change
- Before: one OpportunityHistory row `008i8000005SLl1AAG`, Prospecting, `SystemModstamp` `05:26:44`.
- `PATCH /sobjects/Opportunity/006i8000003nc42AAA {"StageName":"Qualification"}` at about 05:27:52.
- `SELECT ... FROM OpportunityHistory WHERE SystemModstamp > 2026-12-22T05:27:...Z` returned two rows:
  the new Qualification row `008i8000005SNmoAAG` (`CreatedDate` `05:27:52`) and the old Prospecting
  row `008i8000005SLl1AAG`, whose `SystemModstamp` moved to `05:27:52` while its `CreatedDate` stayed `05:26:44`.

## Clean up
All three Accounts and their Contacts and Opportunities were deleted (recycle bin). `SELECT ... WHERE Name LIKE 'P84%'` returns 0.
