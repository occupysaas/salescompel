# Plan 62 validation-rule probe

This probe produced `internal/validation/testdata/observed.json`. Findings
are in
[docs/compat/plan-62-validation-rules.md](../../../docs/compat/plan-62-validation-rules.md).
It runs against the reference org alias `salescompel-reference-admin-fresh`
with the Salesforce CLI (`sf`), as an unmodified client: deploys and
retrieves through `sf project`, REST and Bulk 2.0 requests through
`sf api request rest -i`, record deletes through `sf data delete record`.

Raw captures hold record IDs and stay private. Every script writes under
the directory named by `P62_CAPTURES`, which must be outside the
repository:

- `raw/<case-id>.json`: one capture per case;
- `state.json`: the records, rules and fields the probe created and has not
  yet removed;
- `work/`: the generated source-format projects and destructive packages.

The edition allows no custom objects, and Contact has no free custom-field
slot after Plan 60, so rules use standard fields on Contact and Opportunity.
Each scenario deploys its rules as
`objects/<Object>/validationRules/<Name>.validationRule-meta.xml`, runs its
requests, and removes the rules with a destructive deploy.

## Run (2026-12-13)

From this directory, with `export P62_CAPTURES=<private dir>`:

1. `python3 s1_errors.py`: error bodies (`error-*`), several rules
   (`multi-all-fail`, `multi-some-fail`, `multi-update`) and no-op updates
   (`noop-update*`).
2. `python3 s2_order.py`: `multi-order`, six rules that separate name,
   message, field and creation order.
3. `python3 s3_write.py`: `isnew-*`, `ischanged-*`, `priorvalue-*`. Each
   update case reads the stored values first and records them as `setup`.
4. `python3 s4_blank_runtime.py`: `blank-*` on Opportunity (twelve rules at
   once; each message names its rule) and `runtime-*`.
5. `python3 s5_batch.py`: `collections-allornone-{true,false}-{create,update}`
   and `bulk-insert-two-failing` (a Bulk 2.0 insert job with one passing
   and two failing rows; failed and successful result CSVs). The
   2026-12-13 raw capture is named `bulk-insert-one-failing`; the exporter
   renames it.
6. `python3 s6_cross.py`: `crossobject-parent-field` and `blank-lookup`.
7. `python3 s7_deploy.py`: `deploy-*` invalid rules, `isnew-in-field*`
   (check-only deploys of formula fields on Opportunity),
   `deploy-delete-referenced` and `deploy-retype-referenced` (a real custom
   field `Opportunity.P62_Ref__c`), and `retrieve-order`.
8. `python3 cleanup.py`. It deletes what `state.json` still lists and prints
   the org state.
9. `python3 s8_followup.py`: `deploy-retype-referenced-empty`,
   `deploy-rescale-referenced`, `deploy-retype-unreferenced`
   (`Opportunity.P62_Ref2__c`) and `priorvalue-picklist-bare`.
10. `python3 cleanup.py` again. The final output is in the record's Cleanup
    section.

Run `cleanup.py` after any script that stops early. Successful creates made
by a case are tracked, so they are removed too.

## Export

`python3 export.py ../../../internal/validation/testdata/observed.json`

The output depends only on `raw/`, so it is the same bytes on every run.
The exporter replaces record, job, org and user IDs with placeholders per
key prefix, numbered in order of first appearance across the cases sorted
by id (`003000000000001AAA`), and replaces session IDs, instance hosts,
usernames and the help link's `instance=`/`release=` values with fixed
tokens. Bulk result CSVs keep exactly one trailing newline (the CLI adds one
when it prints a body).

## Case format

Each case has `id`, `kind` (`rest`, `bulk`, `deploy`, `retrieve`), `object`,
`rules` (name, formula, message, `displayField`, active), `request`
(method, path, body), `status`, `outcome`, `body` (the response; for
deploys `{status, success, componentFailures}`), `captured`, and optionally
`setup` (stored values before an update) and `note`.

`status` depends on the kind:

- `rest` (sObject rows and Collections): the HTTP status.
- `bulk`: null. The HTTP statuses of the result downloads are in
  `body.resultStatus` (`failedResults`, `successfulResults`). The
  2026-12-13 capture predates that field, so the exported case says so in
  its note.
- `deploy` and `retrieve`: null. `outcome` holds the Metadata API result,
  `Succeeded` or `Failed` (for deploys, the same as `body.status`).

`state.json` also lists Bulk job ids from the moment a job is created.
`cleanup.py` deletes the rows each job inserted (from its successful
results) and then the job. A job leaves the state file only after both
succeed; if a download or delete fails, cleanup exits non-zero and keeps
the job tracked, so running it again finishes the work.
