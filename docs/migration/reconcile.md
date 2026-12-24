# Checking a load or export

Run `salescompel import reconcile` on a machine with the operator connection
`MIGRATION_DATABASE_URL`. It reads the tenant and writes reports to disk.

```sh
salescompel import reconcile --tenant "$TENANT" --metadata metadata.zip \
  --out ./load-check ./data-export.zip
salescompel import reconcile --tenant "$TENANT" --out ./export-check ./bundle
```

Use the same inputs, paths and metadata ZIP as the load. For a bundle, pass
its path as the final argument. For raw exports, `--source-org` overrides the
source org inferred from the manifest or Organization.csv (fallback
`unknown`). Use `--namespace`
and `--max-entry-size` as for the load. The default report directory is
`./reconcile-report`. Use a fresh directory or pass `--force` to replace a report.

**Load mode** takes precedence. A matching completed run supplies the source
ID mappings, acting user and finish time. If the inputs moved, get the
completed run ID from the load report or `import load --status --tenant "$TENANT"`
and pass `--run <id>`. User rows are checked by mapping.

**Export mode** checks a bundle against the tenant whose org ID it carries.
It compares by ID, including user values, using the manifest creation time.
The reverse check looks for records missing from the input. Users,
natural-key objects and aliases are excluded from reverse checks.

## Checking a delta

Use the completed load of the final delta. If its path has changed, pass
that load's `--run` ID. Both forms use its ID mappings and finish time.

```sh
salescompel import reconcile --tenant "$TENANT" --out ./delta-check ./delta2
salescompel import reconcile --tenant "$TENANT" --out ./chain-check \
  --base ./full --base ./delta1 ./delta2
```

The first command checks only the rows and listed deletions in `delta2`.
A deleted target can be absent or in the recycle bin. A live target gives
`value-differs` on `IsDeleted` unless the load kept a conflict. The command
skips the reverse check because a delta omits unchanged rows.

For a full comparison, repeat `--base` in order, starting with the full
bundle and ending with the delta immediately before the final argument.
Each delta must name the preceding manifest's SHA-256. A missing or
mismatched link gives exit 3. For each object the latest row for an ID
wins. A deletion removes the row until a later delta restores it. The
reverse check also finds live records added by hand in the compared
objects. These appear as `record-not-exported` and give exit 4. Records
that another source org loaded into the tenant are not reported, as in a
full reconcile. A base loaded before delta loads existed is found through
the `--base-run` that the next delta recorded. If a layer has no completed
load, the command gives exit 5. Reconcile reads the outcomes of an
`--on-conflict overwrite` retry and of the run it retried, so rows that
failed in the first run stay explained.

Row numbers refer to the original CSV in the bundle that supplied the
row. Deletion checks use the row in `deleted/<Object>.csv` and do not
increase the data row count.

## Reading the verdict

The summary is `reconcile: <mode>, <n> unexplained, <m> explained, report <dir>`.

| Exit | Meaning | Next step |
| --- | --- | --- |
| 0 | Zero unexplained differences | Review explained counts and decide whether the documented losses are acceptable. |
| 4 | Unexplained differences | Investigate the named objects, rows and fields. |
| 5 | Nothing to compare against | Check the tenant, source org, input paths and completed load run. |
| 3 | Invalid input | Inspect the input and its manifest. |
| 1 | Could not run | Check the command, operator connection and report directory. |

Start with unexplained differences in `reconcile-report.md`.
`reconcile-report.json` (format `salescompel-reconcile-report`, version 1)
includes counts by object and code, ignored columns and object digests.
Each input row contributes once to matched, differs, absent or not-compared.
Extras count reverse-check findings. One row can have several difference
codes. The changed-record summary is bounded. For all occurrences, use
`differences/<Object>.csv` to locate the source row, source and target IDs,
code, explanation flag and affected fields. Compare values privately using
the source and target. The report carries no record values. Permissions,
sharing and reports need separate verification.

## Explained differences

Load failures and skips also retain the code from the load's row outcome.
Look up that row in the [load report](load.md) and resolve the original
cause before accepting the loss.

### delta-conflict-kept

The loader kept a tenant edit instead of applying the listed fields or
deletion. Check the conflict in the load report before deciding which
version to keep.

### delete-not-loaded

The deletion has no loaded target for this source ID. Check whether the
base omitted the record or the original load skipped it.

### delta-deletions-incomplete

The source could not list every deletion for this object. Check the reason
and any available start time in the report notes. Verify the missing
period against the source before relying on this comparison.

### id-remapped

The source ID mapped to a different target ID. Use the target ID to verify the record and its references.

### reference-unresolved

The load could not resolve a source reference. Locate its target in the input and check whether it loaded.

### user-skipped

A source identity resolved through an alias. Check the user mapping and confirm the resulting identity is intended.

### owner-queue-mapped

A source queue resolved through an alias. Verify who owns the resulting record.

### owner-substituted

The load used a fallback owner. Check the original owner and the acting user's ownership before accepting it.

### audit-user-substituted

An audit field used a fallback user. Check the source user and keep the original audit provenance.

### derived-child-missing

A missing child accounts for a difference in a derived field. Find that child's load outcome and investigate the loss.

### changed-after-load

The target was modified after the load finished. Review the named fields with the person who made the edit.

### changed-after-export

The target changed after the export reference time. Repeat the export from a quiet tenant if you need a consistent copy.

### deleted-after-load

The loaded record is in the recycle bin. Confirm the deletion or restore it and reconcile again.

### deleted-after-export

The exported record is now in the recycle bin. Confirm when it was deleted before relying on the bundle.

### other-input

The mapping belongs to another input. Check its load run before treating the extra record as a duplicate.

### load-gap

A documented loader limitation affects the comparison. Check the ignored columns and the [load gaps](load.md#known-gaps-first).

### object-absent

SalesCompel doesn't have the object, so its rows weren't loaded. The dry run listed it as a blocker, which the load accepted.

### source-deleted

The source marks the row deleted. Confirm you intended to migrate only live records.

## Unexplained differences

### value-differs

A comparable field differs after applying the load rules. Compare the named field on the source row and target ID.

### derived-differs

A computed field differs. Check child amounts, counts and links before accepting the total.

### record-missing

The expected record cannot be found. Check the target ID, load outcome and any purge history.

### record-not-exported

A target record is missing from the bundle. Check the object's CSV and repeat the export during a quiet period.

### object-not-exported

A populated object has no corresponding export data. Review the object selection and manifest omissions.

### user-unmapped

A source user or user reference has no valid mapping. Check User.csv, the users mapping and the load report.

### file-differs

A file body is missing or its checksum differs. Check the attachment or version ID, manifest digest and stored bytes.

### delta-delete-invalid-target

A deletion row's source ID maps to a record of another object. The load
failed that row with the same code; the difference counts as explained when
the load recorded it. Check the deletion file and the target mapping.

## Report note

### input-hash-differs

The input hash differs from the explicitly selected run. Verify that the files
belong to that run, especially after moving them. This note adds no difference
to the verdict.
