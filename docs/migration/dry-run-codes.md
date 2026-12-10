# Dry-run reason codes

Every item in a dry-run report has a reason code. This page says what each
code means, what happens after a load, and what would remove it. The reports
link here. See the [dry-run guide](dry-run.md) for how to read a report.

A blocker means the org would behave differently, or data would be lost. A
warning means something visible changes but behavior and data are kept. Info is
recorded for completeness. An invalid item means the input itself could not be
trusted.

## How the report groups items

`report.md` has these sections: Blockers, Invalid input (only when there is
some), Warnings, Supported and Notes. Supported lists the items that load
cleanly, as counts per area and type. Notes appears only when there are items
that are not supported, yet are neither blockers nor warnings. These are info
items such as `computed-value-dropped`, `object-absent-empty`,
`package-object` and `package-column`. Notes show counts only. Nothing in
Notes stops a load. The full list is always in `report.json`.

The code `file-orphan` is the one warning with classification
`inaccessible`: the binary is in the input, but no row refers to it.

## path-unsafe

The input has an entry whose path could escape its folder: it is absolute, has `..`, a backslash, a drive letter or a NUL byte, or it is a symbolic link.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Rebuild the ZIP or folder with plain relative paths and no links.

## path-duplicate

Two entries in one input have the same path, either exactly or ignoring letter case, such as `Account.csv` and `account.csv`.

**After a load:** Nothing loads. The input is invalid, because the entries would collide on a case-insensitive disk.

**To remove it:** Remove or rename one of the two entries.

## size-limit

An entry is larger than the limit (10 GB by default) or compressed more than 100 to 1. A bundle's `metadata/` folder is held to Plan 35's limits: 39 MB compressed, 400 MB uncompressed, 10,000 files. A `--metadata` ZIP over those limits is `metadata-invalid` instead.

**After a load:** Nothing loads. The input is invalid, because a file like this is often a ZIP bomb.

**To remove it:** If the file is genuine, pass a larger `--max-entry-size` for data entries. Trim a bundle's `metadata/` folder to the types you need.

## archive-corrupt

A ZIP does not open, or one of its entries fails its checksum.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Download or export the file again and check that the transfer finished.

## encoding-not-utf8

A CSV file is not UTF-8, or it contains NUL bytes. A leading byte order mark is fine. A metadata XML file that is not UTF-8 is `metadata-invalid` instead.

**After a load:** Nothing loads. The input is invalid, because the text would be read wrongly.

**To remove it:** Save the file as UTF-8 and export it again if needed.

## csv-malformed

A CSV file breaks RFC 4180: an unbalanced quote, rows with different column counts, a duplicate header (any case) or a blank header. A zero-byte file or a file of one line feed is not malformed; it is an object with no rows.

**After a load:** Nothing loads. The input is invalid. The report gives the row numbers it could find. Values in that file are not judged.

**To remove it:** Fix or re-export the file.

## manifest-invalid

A bundle's `manifest.json` is not valid: it is not valid JSON, has the wrong `format`, or has a `version` above 1. (An input is a bundle because it has `manifest.json`, so this never means the file is missing.)

**After a load:** Nothing loads. The input is invalid. For a newer version, the message names the highest version this build reads.

**To remove it:** Rebuild the bundle with the extractor, or use a SalesCompel build that reads the newer version.

## hash-mismatch

A bundle file's size or SHA-256 differs from the manifest.

**After a load:** Nothing loads. The input is invalid, because the file may have been damaged or changed after it was listed.

**To remove it:** Rebuild the bundle, or copy it again and compare the hash.

## file-missing

A file is missing. In a bundle, the manifest lists a file that is not there. In the data, a row of Attachment or ContentVersion points at a binary that is not in the input, or has no usable reference to one.

**After a load:** For a bundle file the input is invalid. For a data row it is a blocker: after a load, the record would exist without its file.

**To remove it:** Add the binary to the input. For a bundle, list it in the manifest with its hash. A ContentVersion row that holds a link in `ContentUrl` needs no binary.

## file-unlisted

A file under `metadata/`, `data/` or `files/` is not listed in the manifest.

**After a load:** Nothing loads. The input is invalid, because unlisted files cannot be checked.

**To remove it:** List the file in the manifest, or remove it.

## folder-unknown

A bundle holds an entry outside `manifest.json`, `metadata/`, `data/` and `files/`.

**After a load:** The entry is ignored. This is a warning, not invalid.

**To remove it:** Remove the entry, or move it into one of the four places.

## input-empty

The input holds no object CSV and no manifest, so there is nothing to read.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Pass an export, a CSV folder or a bundle that has at least one `<Object>.csv`.

## object-split-mismatch

An object appears in more than one input, and the headers differ. Parts of one object, including file names that differ only in letter case, are merged only when their headers are the same, compared ignoring letter case.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Re-export the parts together, or pass only the parts from one export.

## metadata-invalid

The metadata ZIP failed Plan 35's checks: it is not a ZIP, a file is not well-formed XML, a package.xml is missing or a component is malformed. The message, line and column come from Plan 35.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Fix the file named in the message, or retrieve the metadata again.

## metadata-missing

No `--metadata` ZIP and no `metadata/` folder was given.

**After a load:** The report cannot see Apex, flows, formulas or validation rules, so the best verdict is ready with warnings. After a load, any of those that the org had would be missing.

**To remove it:** Retrieve the metadata and pass it with `--metadata`, or use a bundle that holds it.

## apex-not-run

The metadata holds an Apex class, trigger, page or component.

**After a load:** After a load the code is stored and comes back on retrieve, but it never runs. Triggers do not fire and classes are not called. This is a blocker.

**To remove it:** Nothing in this release runs Apex. Remove the code from the input if you accept the behavior change, or wait for a release that runs it.

## custom-ui-not-run

The metadata holds a Lightning web component, an Aura bundle, or a Lightning page that places a component that is not one of the platform's own.

**After a load:** The component is stored but never renders. Pages that depend on it will not work. This is a blocker.

**To remove it:** Remove the custom component from the page or from the input, or accept the loss.

## package-not-run

The metadata holds an installed package, or components in a namespace that is not the org's own. One item is reported per namespace.

**After a load:** The package's code and settings are stored but never run. This is a blocker, once per namespace.

**To remove it:** Pass `--namespace` if the namespace is your own. Otherwise remove the package's components or accept the loss.

## flow-inactive

The metadata holds a flow whose status is Active.

**After a load:** The flow is stored but never starts. Whatever it automated no longer happens. This is a blocker.

**To remove it:** Replace the flow with manual steps, or accept the loss. Deactivating it in the source org turns this into `flow-stored`.

## flow-stored

The metadata holds a flow that is not active (draft, obsolete or invalid draft).

**After a load:** It is stored and comes back on retrieve. It would not have run anyway. This is a warning.

**To remove it:** Nothing is needed.

## automation-inactive

The metadata holds a workflow rule, approval process, assignment rule, auto-response rule, escalation rule or workflow file with an active entry.

**After a load:** It is stored but never fires. This is a blocker.

**To remove it:** Replace it with manual steps, or accept the loss. Deactivating it in the source org turns this into `automation-stored`.

## automation-stored

The same kinds of automation, with no active entry.

**After a load:** Stored, never fires, and would not have fired anyway. This is a warning.

**To remove it:** Nothing is needed.

## validation-rule-inactive

The metadata holds a validation rule with `active` set to true.

**After a load:** The rule is stored but not enforced. After a load, records that Salesforce would have refused are accepted. This is a blocker.

**To remove it:** Enforce the rule some other way, or accept the looser checks. An inactive rule is `config-stored`.

## formula-not-live

A custom field has a formula.

**After a load:** The field definition is stored, but the value is not calculated and its column is not loaded. This is a blocker. The data column, if any, shows as `computed-value-dropped`.

**To remove it:** Replace the formula with a plain field you fill yourself, or accept that the value is missing.

## rollup-not-live

A custom field is a roll-up summary.

**After a load:** The definition is stored but the total is never calculated. This is a blocker.

**To remove it:** Calculate the total outside SalesCompel, or accept that it is missing.

## field-type-stored

A field type that SalesCompel keeps without a column, such as location, rich text or encrypted text. It appears on a metadata item (blocker) and on the data column for it (info).

**After a load:** The definition comes back on retrieve, but the values are not stored.

**To remove it:** Change the field to a type SalesCompel stores, or accept the loss.

## security-not-enforced

The metadata holds sharing rules, roles, groups or territories.

**After a load:** They are stored but not enforced. Users see fewer records than in Salesforce, because access fails closed. This is a blocker.

**To remove it:** Use SalesCompel's own roles, groups and sharing rules after the load, or accept the difference.

## login-restriction-not-enforced

The metadata holds a sign-in restriction that SalesCompel does not enforce: login IP ranges, login hours or login flows on a profile, a profile session setting, or the org's security settings.

**After a load:** The restriction is stored but not applied. Users can sign in more broadly than in Salesforce. This is a blocker, because it loosens access.

**To remove it:** Restrict sign-in outside SalesCompel (for example at the network edge), or accept the difference.

## permission-stored

A profile or permission set holds entries that SalesCompel stores but does not enforce, such as tab settings or Apex access.

**After a load:** The entries come back on retrieve. The user can do less than in Salesforce, never more. This is a warning.

**To remove it:** Nothing is needed, unless users miss a permission. Grant it with a supported setting.

## duplicate-rule-inactive

The metadata holds an active duplicate rule or matching rule. A matching rule with status Active, Activating or Deactivating counts as active.

**After a load:** The rule is stored but never runs, so duplicates are not caught. This is a blocker.

**To remove it:** Check for duplicates before the load, or accept the loss. A rule that is not active is `config-stored`.

## object-kind-unsupported

The metadata holds an object of a kind SalesCompel does not support: custom metadata type (`__mdt`), platform event (`__e`), external object (`__x`), big object (`__b`), knowledge article (`__kav`), Data Cloud object (`__dlm`, `__dll`, `__chn`) or a custom setting.

**After a load:** The definition is stored. The object does not exist and its data cannot load. This is a blocker.

**To remove it:** Remove the object from the input, or accept the loss.

## object-absent

The object is not in SalesCompel. In the metadata it is a standard object that SalesCompel lacks (a warning: the definition is stored, not applied). In the data it is a CSV file with rows for an object the tenant does not have and the metadata does not create (a blocker).

**After a load:** After a load, the rows for that object are not loaded.

**To remove it:** Add the object to the metadata so Plan 35 creates it (custom objects only), or remove the CSV file if you accept the loss.

## presentation-stored

The metadata holds list views, layouts, tabs, apps, reports, dashboards, email templates, labels, translations or similar presentation items.

**After a load:** They are stored and come back on retrieve, but they have no effect in SalesCompel. This is a warning.

**To remove it:** Nothing is needed. Rebuild what you need with the app's own tools.

## asset-stored

The metadata holds static resources, documents or content assets.

**After a load:** They are stored but not served. This is a warning.

**To remove it:** Host the files elsewhere if pages or emails need them.

## config-stored

The metadata holds configuration that is stored and has no effect: value sets, custom permissions, quick actions, paths, business processes, sharing reasons, record types, queues, Lightning pages without custom components, inactive validation rules and inactive duplicate rules.

**After a load:** It comes back on retrieve but changes nothing. This is a warning.

**To remove it:** Nothing is needed.

## integration-not-run

The metadata holds custom metadata records, remote site settings, named credentials, external data sources, connected apps or auth providers.

**After a load:** They are stored but nothing uses them. Integrations and code that depend on them will not work. This is a blocker.

**To remove it:** Set up the integration again through SalesCompel's supported routes, or accept the loss.

## settings-stored

The metadata holds an organization settings file (a type whose name ends in `Settings`).

**After a load:** It is stored but changes no behavior. This is a warning.

**To remove it:** Nothing is needed. Set the options that SalesCompel has in its own setup.

## type-not-reviewed

The metadata holds a type that the dry run has no rule for, a custom object Plan 35 does not apply, or a file that is not XML and not code.

**After a load:** The item is stored and the report cannot say what it does, so it counts as a blocker. A new type cannot pass by accident.

**To remove it:** Report the type so a rule is added, or remove the item from the input.

## value-rejected

Some values in a column cannot be stored in the field: text that is too long, a number that does not fit, a bad date, a value outside a restricted picklist, and the like. The report gives the count and the first five row numbers, never the values.

**After a load:** After a load those rows would be refused or changed. This is a blocker, not an invalid input: the file itself is fine.

**To remove it:** Fix the values in the source, or change the field definition in the metadata.

## object-absent-empty

A CSV file is for an object that SalesCompel does not have, and it has no rows.

**After a load:** Nothing is lost. This is info.

**To remove it:** Nothing is needed.

## field-absent

A column has no field in the tenant and none in the metadata.

**After a load:** After a load the column's values are dropped. This is a blocker.

**To remove it:** Add the field to the metadata so Plan 35 creates it, or remove the column if you accept the loss.

## system-field

The column is one the load sets itself or keeps as history: `Id`, the created and modified dates and users, `SystemModstamp`, `IsDeleted`, the view dates and `OwnerId`.

**After a load:** The load handles it. This is info.

**To remove it:** Nothing is needed.

## computed-value-dropped

The column holds the value of a formula or roll-up field.

**After a load:** The value is not loaded, because SalesCompel does not calculate or store it. This is info. The blocker is on the field's metadata item (`formula-not-live` or `rollup-not-live`).

**To remove it:** Nothing is needed for the data. See the field's own code.

## field-not-exported

The metadata defines a field that the object's CSV does not contain.

**After a load:** The field exists after the load, with no values. This is a warning, because the export may have left out data that you expect.

**To remove it:** Export the field too, or confirm that it is meant to be empty.

## id-column-missing

The object's CSV has no `Id` column.

**After a load:** The load skips every row of the object and reports `id-column-missing` as a blocker, because without a source ID it cannot tell whether a row was loaded before, and loading it again could duplicate records. This is a warning in the dry run.

**To remove it:** Export the `Id` column too.

## extractor-inaccessible

A bundle's manifest lists something the extractor could not read, such as a field hidden from the extracting user.

**After a load:** That data is not in the input, so it cannot be loaded. This is a warning, and the extractor's reason is shown.

**To remove it:** Give the extracting user access and extract again.

## file-orphan

A binary file in the input has no Attachment or ContentVersion row that points at it. It is reported with classification `inaccessible`, as a warning. The count is not reported when a file object could not be read in full, or when a file object lacks its key column (`Id`, or `SalesCompelFileSha256` in a bundle).

**After a load:** The file is not loaded.

**To remove it:** Remove the file, or add the row that refers to it.

## package-object

The object belongs to a package namespace that the metadata lists. It is info, because the namespace's `package-not-run` blocker already covers it.

**After a load:** The object and its rows are not loaded.

**To remove it:** See `package-not-run`.

## value-unlisted

Some values are not in the field's picklist, and the picklist is not restricted. The report gives the count and the first five row numbers.

**After a load:** The values load as they are. This is info. Values that the metadata marks as inactive are accepted without a note.

**To remove it:** Add the values to the picklist if you want them listed.

## package-column

The column belongs to a package namespace that the metadata lists. It is info, because the namespace's `package-not-run` blocker already covers it.

**After a load:** The column's values are not loaded.

**To remove it:** See `package-not-run`.
