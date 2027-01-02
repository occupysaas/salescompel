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

A bundle holds an entry outside `manifest.json`, `metadata/`, `data/`, `files/` and `deleted/`.

**After a load:** The entry is ignored. This is a warning, not invalid.

**To remove it:** Remove the entry, or move it into one of the five places.

## input-empty

The input holds no object CSV and no manifest, so there is nothing to read.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Pass an export, a CSV folder or a bundle that has at least one `<Object>.csv`.

## object-split-mismatch

An object appears in more than one input, and the headers differ. Parts of one object, including file names that differ only in letter case, are merged only when their headers are the same, compared ignoring letter case.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Re-export the parts together, or pass only the parts from one export.

## metadata-invalid

The metadata ZIP failed Plan 35's checks: it is not a ZIP, a file is not well-formed XML or a package.xml is missing. The message, line and column come from Plan 35.

**After a load:** Nothing loads. The input is invalid.

**To remove it:** Fix the file named in the message, or retrieve the metadata again.

## metadata-refused

A metadata file was read, but the deploy refuses a component in it: for example a profile that names a custom field which isn't in the export, an email template whose folder is missing, or a formula with an error. The message says why.

**After a load:** This is a blocker. With `--accept-blockers` the load leaves the component out, goes on with the rest, and lists it in the load report under "Metadata left out".

**To remove it:** Fix the component in Salesforce and export again, or leave it out of the export.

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

The metadata holds a flow whose status is Active, or a flow definition (`FlowDefinition`) that names an active version (`activeVersionNumber` above 0).

**After a load:** The flow is stored but never starts. Whatever it automated no longer happens. This is a blocker. For a flow, the message names up to three parts that SalesCompel can't run yet (the flow's type, or an element and its name) and counts the rest. Setup → Flows lists them all.

This also covers the flows that a subflow calls: the calling flow is reported when one of them is missing, calls itself, or can't be called because it has a trigger or screens. The import's version of a called flow counts before the one already stored.

A process (Process Builder) is a flow too. One that can't run is reported with the reasons, up to three, for example an email alert. A process that launches a flow is also reported when that flow is missing, isn't active or can't run.

**To remove it:** Replace the flow with manual steps, or accept the loss. Deactivating it in the source org turns this into `flow-stored`.

## flow-stored

The metadata holds a flow that is not active (draft, obsolete or invalid draft), or a flow definition that names no active version.

For a flow, the message names its first parts that SalesCompel can't run yet, as for `flow-inactive`.

**After a load:** It is stored and comes back on retrieve. It would not have run anyway. This is a warning.

**To remove it:** Nothing is needed.

## automation-inactive

The metadata holds a workflow rule, approval process, assignment rule, auto-response rule, escalation rule or workflow file with an active entry.

An active Lead assignment rule that SalesCompel can run is applied instead; when it can't run, the message names its first reasons and counts the rest.

Each active rule of a workflow file has an item of its own. A rule that SalesCompel can run is applied instead, with `workflow-action-not-run` when some of its actions are left out. When a rule can't run, the message says why. The dry run lists every active rule of the file, also when `package.xml` names only some of them.

**After a load:** It is stored but never fires. This is a blocker.

**To remove it:** Replace it with manual steps, or accept the loss. Deactivating it in the source org turns this into `automation-stored`.

## automation-stored

The same kinds of automation, with no active entry.

**After a load:** Stored, never fires, and would not have fired anyway. This is a warning.

**To remove it:** Nothing is needed.

## assignment-users-missing

The metadata holds an active Lead assignment rule that SalesCompel can run, but the deploy check against the target refused it only because of its user assignees: a user the target doesn't have, or one who is inactive or can't read leads there.

**After a load:** The rule is stored inactive, because the load creates users after the metadata. New leads keep the owner they are created with until the rule is activated. This is a warning.

**To remove it:** After the users are loaded, make sure each assignee is active and can read leads, then activate the rule in Setup → Assignment rules.

## workflow-action-not-run

The metadata holds an active workflow rule that SalesCompel can run, but not with all of its actions, for example because one is an email alert or an outbound message that sends a field SalesCompel can't send. The message names those actions. It also names an action that runs but whose assignee notification isn't sent.

**After a load:** The rule is active and its other actions run. The named ones don't. This is a warning.

**To remove it:** Replace the named actions another way, or remove them from the rule. SalesCompel doesn't run email alerts yet. Setup → Workflow rules shows why each action doesn't run.

## outbound-field-unsupported

The metadata holds an outbound message with a field that SalesCompel can't send: an address, a location, file content, an encrypted field, or a field that is only stored.

**After a load:** The message is stored and comes back on retrieve, but it is never sent. This is a warning.

**To remove it:** Take the field out of the message, or send its parts in fields of their own.

## outbound-held

The metadata holds an outbound message that SalesCompel can send.

**After a load:** The message is there with its switch off, so nothing is queued and its endpoint is never called. A rule that uses it is active and its other actions run. This is a warning.

**To remove it:** Check the message's endpoint, fields and user to send as, then turn the message on in Setup when the outside system may be called.

## assignment-email-not-sent

The metadata holds an active Lead assignment rule whose entry names an email template.

**After a load:** The template name is stored and comes back on retrieve, but SalesCompel sends no email when the rule assigns a record. This is a warning.

**To remove it:** Tell the new owners another way, or remove the template from the entry.

## approval-users-missing

The metadata holds an active approval process that SalesCompel can run, but it names users, roles or groups (as approvers or allowed submitters) that the target doesn't have yet.

**After a load:** The process is stored inactive, because the load creates users after the metadata. Records can't be submitted to it until it is active. This is a warning.

**To remove it:** After the users are loaded, deploy the process again: a process with the same steps is then stored active.

## approval-action-not-run

The metadata holds an approval process with an action SalesCompel stores but doesn't run, such as an email alert or an outbound message. The message on the process names it.

**After a load:** The process runs and its field updates and tasks run. The named actions don't. This is a warning.

**To remove it:** Replace the named actions another way, or remove them from the process. SalesCompel doesn't run email alerts yet.

## approval-approver-unsupported

The metadata holds an approval process with a step whose approvers include a queue or the user hierarchy field (`userHierarchyField`), which SalesCompel can't assign.

**After a load:** A step that still has a user, a user lookup field or a chosen approver runs with those. A step with none makes the process inactive, and the dry run reports `automation-inactive` for it. This is a warning.

**To remove it:** Name users or a user lookup field instead of the queue or hierarchy field.

## approval-submitter-unsupported

The metadata holds an approval process that allows a kind of submitter SalesCompel matches to nobody, such as portal or partner users.

**After a load:** Those people can't submit records. The process runs for its other submitters. This is a warning.

**To remove it:** Nothing is needed unless those users submit records; SalesCompel has no portal users.

## validation-rule-unsupported

The metadata holds an active validation rule that the SalesCompel rule engine cannot compile, for example because its formula uses `$Setup` or a field that does not exist.

**After a load:** The rule is stored but not enforced, so records that Salesforce would have refused are accepted. This is a blocker. The message names the engine's problem with the formula.

**To remove it:** Rewrite the formula so the engine accepts it, or deactivate the rule and accept the looser checks. A rule that is not active is `config-stored`.

## validation-rule-rejects-rows

An active validation rule that the engine accepts would refuse some of the exported rows. The dry run evaluates each such rule against the export as if every row were new; rows with a value the field cannot take are not evaluated and are counted separately.

**After a load:** `salescompel import load` skips validation rules by default, so these rows load. With `--validation-rules=run`, the load refuses them and lists them in its report. This is a warning. The item gives the number of rows and up to five example source record IDs.

**To remove it:** Fix the rows in the source org, or load without running the rules. A rule that uses `ISCHANGED` or `PRIORVALUE` cannot be tested against the export; its item is supported with a note that says so.

## formula-not-live

A custom field has a formula that SalesCompel does not calculate yet. The item's message gives the reason, for example a function or a return type a later release adds. A formula the engine accepts is calculated and has no such item.

**After a load:** The field definition is stored, but the value is not calculated and its column is not loaded. This is a blocker. The data column, if any, shows as `computed-value-dropped`.

**To remove it:** Replace the formula with a plain field you fill yourself, or accept that the value is missing.

## rollup-not-live

A custom field is a roll-up summary that SalesCompel cannot calculate yet. SalesCompel calculates a `COUNT`, `SUM`, `MIN` or `MAX` over the rows of a custom detail object; a supported roll-up shows as applied and raises no item. The message names the reason a definition is kept instead:

- the detail object is a standard object;
- the summarized field or a filter field is itself a formula or a roll-up;
- a filter uses a relative date (such as `LAST_N_DAYS:30`) or compares with another field;
- a filter field is kept only as a stored definition (a Time field, a picklist on a global value set);
- a price book entry cascade can delete the detail rows.

A definition that is not valid at all (an unknown field, an unknown filter operation) shows as `metadata-refused` instead.

**After a load:** The definition is stored but the total is never calculated. This is a blocker. The data column, if any, shows as `computed-value-dropped`.

**To remove it:** Change the definition so none of the reasons applies (for example, summarize a plain field or use a fixed date in the filter), calculate the total outside SalesCompel, or accept that it is missing.

## field-type-stored

A field type that SalesCompel keeps without a column, such as location, rich text or encrypted text. It appears on a metadata item (blocker) and on the data column for it (info).

**After a load:** The definition comes back on retrieve, but the values are not stored.

**To remove it:** Change the field to a type SalesCompel stores, or accept the loss.

## territory-rule-inactive

An active territory assignment rule (`Territory2Rule`) has an item SalesCompel can't evaluate: a field Account doesn't have, a comma-separated value, a multi-select picklist, a relationship field, or the `within` distance operation.

**After a load:** The rule and its items are loaded, but inactive. It places no accounts. The territories, the users in them and the other rules work.

**To remove it:** Change the item to a field and an operation SalesCompel evaluates, then redeploy the rule. Imported placements remain manual.

## security-not-enforced

The metadata holds sharing rules, roles, groups or territories of the original territory management (`Territory`). Enterprise Territory Management (`Territory2Model`, `Territory2`, `Territory2Type` and `Territory2Rule`) is loaded and enforced.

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

The metadata holds an active duplicate rule or matching rule that SalesCompel stores but can't run. SalesCompel runs duplicate rules and matching rules, so most are applied and not reported. This code is left for a duplicate rule with conditions (`duplicateRuleFilter` items) or without a matching rule, and for a rule on a standard object SalesCompel lacks. The message gives the reason when the deploy check has one. A matching rule with status Active, Activating or Deactivating counts as active.

**After a load:** The rule is stored but never runs, so the duplicates it would catch are not caught. This is a blocker.

**To remove it:** Remove the conditions if the rule should run for every record, check for duplicates before the load, or accept the loss. A rule that is not active is `config-stored`. The data load itself never runs duplicate rules.

## object-kind-unsupported

The metadata holds an object of a kind SalesCompel does not support: custom metadata type (`__mdt`), platform event (`__e`), external object (`__x`), big object (`__b`), knowledge article (`__kav`), Data Cloud object (`__dlm`, `__dll`, `__chn`) or a custom setting.

**After a load:** The definition is stored. The object does not exist and its data cannot load. This is a blocker.

**To remove it:** Remove the object from the input, or accept the loss.

## object-absent

The object is not in SalesCompel. In the metadata it is a standard object that SalesCompel lacks (a warning: the definition is stored, not applied). In the data it is a CSV file with rows for an object the tenant does not have and the metadata does not create (a blocker).

**After a load:** After a load, the rows for that object are not loaded.

**To remove it:** Add the object to the metadata so Plan 35 creates it (custom objects only), or remove the CSV file if you accept the loss.

## email-template-not-sent

The metadata holds a Visualforce email template (`type` visualforce) or a Lightning email template (`uiType` SFX or SFX_Sample).

**After a load:** The template is stored and comes back on retrieve, but SalesCompel never sends it. This is a warning.

**To remove it:** Rebuild the template as a text, HTML or custom template with classic merge fields.

## email-template-partial

The metadata holds an email template that SalesCompel sends, but that names a letterhead or carries attachments (`letterhead`, `attachments` or `attachedDocuments`).

**After a load:** The template sends with its subject and body. Its letterhead and its own attachments are stored and come back on retrieve, but they are not part of the email. This is a warning; the item is supported.

**To remove it:** Attach the files when you send the email, or put the letterhead's content into the template's body.

## email-template-supported

The metadata holds a text, HTML or custom email template.

**After a load:** The template deploys, reads as `EmailTemplate` and sends with classic merge fields. This is info; the item is supported.

**To remove it:** Nothing is needed.

## email-folder-admins-only

The metadata holds an email folder (`EmailFolder` or `EmailTemplateFolder`) whose access type is Shared or Hidden, or that names none.

**After a load:** The folder deploys. Its templates are readable only by users with View All Data or Modify All Data, because who the folder is shared with is stored, not enforced, and access fails closed. This is a warning; the item is supported.

**To remove it:** Make the folder public in the source org, or grant View All Data to the users who need its templates.

## email-folder-supported

The metadata holds an email folder (`EmailFolder` or `EmailTemplateFolder`) whose access type is public.

**After a load:** The folder deploys, and every API-enabled user can read its templates. This is info; the item is supported.

**To remove it:** Nothing is needed.

## presentation-stored

The metadata holds list views, layouts, tabs, apps, reports, dashboards, letterheads, labels, translations or similar presentation items.

**After a load:** They are stored and come back on retrieve, but they have no effect in SalesCompel. This is a warning.

**To remove it:** Nothing is needed. Rebuild what you need with the app's own tools.

## asset-stored

The metadata holds static resources, documents or content assets.

**After a load:** They are stored but not served. This is a warning.

**To remove it:** Host the files elsewhere if pages or emails need them.

## config-stored

The metadata holds configuration that is stored and has no effect: value sets, custom permissions, quick actions, paths, business processes, sharing reasons, record types, queues, remote site settings, Lightning pages without custom components, inactive validation rules and inactive duplicate rules.

**After a load:** It comes back on retrieve but changes nothing. This is a warning, except for an inactive validation rule: SalesCompel stores it in its rule table just as Salesforce keeps it, inactive, so it is reported as supported with severity info.

**To remove it:** Nothing is needed.

## integration-not-run

The metadata holds custom metadata records, external data sources, connected apps or auth providers.

**After a load:** They are stored but nothing uses them. Integrations and code that depend on them will not work. This is a blocker.

**To remove it:** Set up the integration again through SalesCompel's supported routes, or accept the loss.

## credential-part-unsupported

A named credential or external credential uses a part SalesCompel refuses, for example a per-user principal, a JWT, AWS or certificate protocol, a private endpoint or a legacy OAuth field. The item says which part.

**After a load:** The deploy refuses the credential, so callouts that use it fail. This is a blocker.

**To remove it:** Change the credential to a supported protocol (no authentication, basic, custom headers or OAuth client credentials) before the load, or set it up again in Setup afterwards.

The same code marks a permission set or profile with a principal access entry (`externalCredentialPrincipalAccesses`) whose external credential is neither in the target nor deployed by this load (absent, deleted, or refused with no earlier copy). The item names the entry. The deploy applies the permission set or profile and drops only that entry, so its users can't use that principal. Deploy the credential first, or grant the access again in Setup once it exists.

## credential-secrets-needed

A named credential or external credential is deployed, but its secrets are not metadata: a basic or OAuth principal's username, password or client secret, a custom principal's parameters, or the password of a legacy named credential sent without one.

**After a load:** The credential exists, but callouts through it fail until the secrets are entered. This is a warning.

**To remove it:** Enter the secrets in Setup after the load. A legacy named credential can also carry its password in the deployed file.

## external-service-converted

An External Service registration's schema (OpenAPI 2.0 or 3.0, JSON or YAML) converts to OpenAPI 3.2 without changing behavior. The item names the source version and the number of active operations.

**After a load:** The registration is deployed, and each active operation can be called from a flow. A retrieve returns the schema as it was deployed. This is information.

**To remove it:** Nothing is needed.

## external-service-blocked

An External Service registration's schema uses something SalesCompel can't convert without changing behavior, for example `allOf`, `oneOf` or `anyOf`, `not`, a discriminator, a callback, a binary body or a cookie parameter, or it can't be read at all. There is one item per place, written as the code and the JSON pointer of that place; no value of the document is quoted. For a 2.0 schema, a pointer that ends in "of the converted document" points into the converted 3.2 document.

**After a load:** The deploy refuses the registration, so flows that call its operations can't be activated. This is a blocker.

**To remove it:** Change the schema so that it no longer uses the construct at each pointer, then deploy it again.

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

## object-calculated

A CSV file is for an object whose rows SalesCompel calculates itself: `ForecastingItem` (from the opportunities, the role hierarchy and the manager adjustments) and `Period` (calendar months, quarters and years).

**After a load:** The file is not loaded and nothing is lost: the forecast numbers come from the loaded opportunities, quotas and adjustments. They can differ from the source where SalesCompel forecasts differently (see the [record](../compat/plan-81-forecasting.md#gaps)). This is info.

**To remove it:** Nothing is needed. Leave the file out of the export if you like.
## person-accounts-disabled

The export has person accounts, and person accounts are not turned on. Run: `salescompel person-accounts enable --tenant <tenant>`

**After a load:** The target cannot store these rows as person accounts. This is a blocker. The row count includes only Account rows with `IsPersonAccount` set to true or 1.

**To remove it:** Replace `<tenant>` with the target tenant ID and run the command before loading. Enabling person accounts is permanent.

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

**After a load:** The value is not loaded. A formula field SalesCompel calculates gets its value from its formula, not from the export. A formula or roll-up it cannot calculate has no value here; a roll-up it calculates is recalculated from the loaded detail rows. This is info in the dry run. In a load report it is a warning, and it also covers columns the record service does not let the load write: auto-number names, `OpportunityLineItem.TotalPrice` when `UnitPrice` is present (the total is calculated from quantity, price and discount), and Opportunity fields that are not createable. The report lists the column names. Where the field is not live, the blocker is on its metadata item (`formula-not-live` or `rollup-not-live`).

**To remove it:** Nothing is needed for the data. See the field's own code.

## field-not-exported

The metadata defines a field that the object's CSV does not contain.

**After a load:** The field exists after the load, with no values. This is a warning, because the export may have left out data that you expect.

**To remove it:** Export the field too, or confirm that it is meant to be empty.

## id-column-missing

The object's CSV has no `Id` column.

**After a load:** The load skips every row of the object and reports `id-column-missing` as a failure in `errors/<Object>.csv` (exit 4), because without a source ID it cannot tell whether a row was loaded before, and loading it again could duplicate records. This is a warning in the dry run.

**To remove it:** Export the `Id` column too.

## extractor-inaccessible

A bundle's manifest lists something the extractor could not read, such as a field hidden from the extracting user.

**After a load:** That data is not in the input, so it cannot be loaded. This is a warning, and the extractor's reason is shown.

**To remove it:** Give the extracting user access and extract again.

## delta-bundle

The input is a delta bundle: `salescompel extract --since` wrote it, and it holds only the records changed, and the records deleted, in the time span the message gives. This is information.

**After a load:** `import load` applies the changes and deletions to the tenant that holds the delta's base. See [Loading a delta](load.md#loading-a-delta).

**To remove it:** Nothing is needed.

## delta-object

One line per object the delta touches, with the number of changed or new records and of deleted records. With `--base`, the line splits changed from new, gives the size of the object in the base, and says how many deleted records the base never held. This is information.

**After a load:** See [`delta-bundle`](#delta-bundle).

**To remove it:** Nothing is needed.

## delta-object-full

The object has no `SystemModstamp` or `LastModifiedDate`, so the extractor can't tell which of its records changed and the delta holds all of them. This is information.

**After a load:** See [`delta-bundle`](#delta-bundle).

**To remove it:** Nothing is needed.

## delta-deletions-incomplete

The source could not list every deletion of this object for the delta's time span. Either the span began before the source's deletion list does (Salesforce keeps about 15 days, less after the Recycle Bin is emptied), and the message gives the time the list begins, or the source refused the request, and the message gives its error code. The changed records of the object are complete; only deletions may be missing. This is a warning.

**After a load:** A record deleted in the source before the list begins is not named in the delta, so it would stay in SalesCompel.

**To remove it:** Take a full extraction, or take deltas more often than every 15 days.

## delta-deletions-unlisted

The source never lists deletions for these objects (their describe says `replicateable` is false). The message names them. This is information: most such objects can't be deleted, or are setup data.

**After a load:** A record of one of these objects that was deleted in the source is not named in the delta.

**To remove it:** Take a full extraction if one of these objects matters to you.

## delta-base-not-given

The delta was read alone. Its rows and files were checked, but not compared with the bundle it continues. This is information.

**After a load:** See [`delta-bundle`](#delta-bundle).

**To remove it:** Pass `--base <bundle>` with the earlier bundle.

## delta-base-mismatch

The bundle given with `--base` can't be compared with this delta: it is not a valid bundle, it is not the bundle the delta was extracted from (the delta records its base's `manifest.json` hash), or the two come from different orgs. This is a blocker, and the report is invalid.

**After a load:** Nothing is loaded.

**To remove it:** Pass the bundle that was given to `extract --since`.

## delta-base-is-delta

The bundle given with `--base` is the one this delta continues, and it is a delta too (a chain: full bundle, delta, delta). It holds only a part of the org's records, so the report does not split changed records from new ones or count against it. This is information.

**After a load:** See [`delta-bundle`](#delta-bundle).

**To remove it:** Nothing is needed.

## delta-base-gap

The delta was extracted with a time, not a bundle, and that time is later than the time the base covers the source up to. Changes made in between are in neither bundle. This is a warning.

**After a load:** Those changes are missing.

**To remove it:** Extract the delta again with `--since <base bundle>`.

## delta-columns-changed

The object's CSV header in the delta differs from the base's: fields were added to or removed from the object, or became visible or hidden to the extracting user, since the base. The message names them. This is a warning.

**After a load:** See [`delta-bundle`](#delta-bundle). The delta's metadata is a full copy and describes the new fields.

**To remove it:** Nothing is needed if the change was intended.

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

## Load codes

The codes below appear in `load-report.json`, `load-report.md` and
`errors/<Object>.csv` from [`import load`](load.md), not in dry-run reports
(except `id-column-missing` and `computed-value-dropped`, above, and `cycle-unbreakable`, which is a command error and not a report item). In a load
report the count per code is per object and pass.

## id-remapped

The row's source ID could not be kept, so the record got a new ID. The report gives a reason: `prefix-mismatch` (the ID's three-character prefix is not the object's), `id-taken` (another record already has that ID) or `id-malformed` (an 18-character ID whose checksum characters are wrong). An ID that cannot be keyed at all fails the row with `MALFORMED_ID` in `errors/<Object>.csv` instead of being remapped.

**After a load:** The record exists under a new ID. The load remembers the source ID, so references to it resolve, and a rerun does not load the row again. A REST `GET` of the record by its old ID answers 404 with a message that names the new ID ([D84-10](../compat/plan-84-delta-load.md#decisions)). This is a warning.

**To remove it:** Nothing is needed for the data. For `prefix-mismatch` on a custom object, load into a tenant where the object has no records, so it can take the source prefix.

## prefix-not-adopted

A custom object has no records yet but kept its own key prefix instead of taking the source's. The report gives a reason: `prefix-mixed` (the input's IDs for the object have more than one prefix), `object-has-records`, `prefix-taken` (another object uses the prefix), `prefix-invalid` or `object-not-custom`.

**After a load:** The object's rows load with new IDs, each reported as `id-remapped` (`prefix-mismatch`). This is a warning.

**To remove it:** Fix the input so the object's IDs share one prefix, or accept the new IDs.

## reference-unresolved

A reference column names a record that was not loaded: not in the input, deleted, failed, or skipped.

**After a load:** An optional lookup is left empty. An unresolved `OwnerId`, `CreatedById` or `LastModifiedById` is substituted with the acting user; the report says so, and the acting user did not create or change the record. A required reference fails the row, and in the files phase a file row whose required parent did not load is skipped. A skipped or failed row is listed in `errors/<Object>.csv` and the run exits 4. A value waiting for pass 2 is not this code: it is counted under `deferred` and is informational.

**To remove it:** Load the missing parent, or fix the reference in the source.

## cycle-unbreakable

Required references form a cycle that no optional lookup can break, so no load order exists. This is not a report item: it never appears in `load-report.json`, `load-report.md` or `errors/<Object>.csv`. It is an error of the command, printed with the objects in the cycle.

**After a load:** The load stops before loading records, naming the objects in the cycle, and exits 1. Metadata and users may already be done; nothing is half-loaded.

**To remove it:** Make one lookup in the cycle optional (not required) in the metadata, then rerun.

## source-deleted

The row has `IsDeleted` true in the source.

**After a load:** The row is skipped. This is a skip and does not change the exit code.

**To remove it:** Nothing is needed.

## user-placeholder

An owner or audit column names a user that `User.csv` does not contain.

**After a load:** An inactive placeholder user named "Migrated user <source ID>" is created with no login, so the record keeps an owner and the history shows who. It is listed under "Created users to review". This is a warning.

**To remove it:** Add the user to `User.csv`, or map the ID to a real user in the users file.

## user-skipped

The users file maps the source user to `skip`.

**After a load:** The user is not created, and records that user owns belong to the acting user (`--as`). This is a warning.

**To remove it:** Map the user to `create` or a username.

## forecast-type-unmapped

A forecast type in the input has no match. SalesCompel forecasts opportunity revenue by close date (`OpportunityRevenue`); quantity, split, product family and territory forecast types don't exist.

**After a load:** The quotas and manager adjustments of that type are not loaded; their rows fail with an unresolved reference. This is a warning, counted once per forecast type.

**To remove it:** Leave that type's `ForecastingQuota` and `ForecastingAdjustment` rows out of the input, or accept that they are not loaded.

## profile-mapped

A source user's profile has no match in SalesCompel.

**After a load:** The user gets the Minimum Access profile, which grants no access to records. This is a warning, counted once per source profile.

**To remove it:** Create the profile first (deploy the metadata) so it matches, then load. Or give the user the right profile before you activate them.

## territory-unmapped

A territory in the input belongs to a territory model or a territory type that is not in the input.

**After a load:** The territory is not created, and the user and account assignments that name it fail as rows with an unknown reference. This is a warning, counted once per territory.

**To remove it:** Export `Territory2Model` and `Territory2Type` with `Territory2`, or deploy the territory metadata before the load so the territories match by name.

## permission-set-managed

A permission set has a namespace (it belongs to Salesforce or a package) and is not in the loaded metadata.

**After a load:** The set is not created, and its assignments are skipped. This is a warning.

**To remove it:** Nothing, if users don't need it here. Otherwise create a permission set with the access they need and assign it.

## permission-set-group

The permission set stands for a permission set group. SalesCompel has no permission set groups.

**After a load:** Its assignments are skipped, so the users miss what the group grants (exit 4).

**To remove it:** Assign the group's permission sets to those users directly.

## permission-set-unmatched

A permission set, or the profile that owns it, is not in the loaded metadata.

**After a load:** The set is not created, because its row holds only part of what it grants. Its assignments fail with `INVALID_CROSS_REFERENCE_KEY` in `errors/PermissionSetAssignment.csv`.

**To remove it:** Export the permission set with the metadata and load again.

## profile-permission-set

The assignment is to a profile's own permission set, which every user of the profile has.

**After a load:** The row is skipped, because SalesCompel makes the assignment with the user. Nothing is lost.

**To remove it:** Nothing is needed.

## group-type-unsupported

The group is of a type SalesCompel does not have, such as a queue or a site's group. Public groups and role groups load.

**After a load:** The group's members are skipped. This is a warning.

**To remove it:** Create a public group with those members if a sharing rule needs it.

## owner-queue-mapped

A record's owner is a queue.

**After a load:** The record is owned by the acting user, because SalesCompel does not load queues as owners. This is a warning.

**To remove it:** Reassign the records after the load.

## owner-no-read

A record's owner has no read access to the object.

**After a load:** The owner is kept anyway, since a load keeps the source's owner, so the owner may not see their own record. This is a warning. Users the load creates are inactive and can read nothing, so all their records show it; it goes away when you activate them.

**To remove it:** Give the owner's profile or permission set read access to the object.

## file-missing

A row (Attachment or ContentVersion) refers to a file that the input does not contain.

**After a load:** The row fails and is listed in `errors/<Object>.csv` (exit 4). A ContentVersion with a `ContentUrl` and no file loads as a link and is not this code.

**To remove it:** Add the file to the input.

## file-corrupt

The row's file is damaged, shorter than its recorded size, or does not match its hash.

**After a load:** The row fails and is listed in `errors/<Object>.csv` (exit 4).

**To remove it:** Export or extract the file again.

## already-loaded

A previous run loaded the row.

**After a load:** The row is skipped and counted as already loaded. A rerun never updates it; a later [delta](load.md#loading-a-delta) can.

**To remove it:** Nothing is needed.

## not-loaded

In pass 2 (references), the row was not loaded in pass 1, so there are no lookups to set.

**After a load:** The row is skipped without a second report line. Pass 1 gives the reason, and the loss is counted there. It does not change the exit code by itself.

**To remove it:** Fix the pass 1 failure and rerun.

## person-contact-merged

The Contact row represents the same person as its Account.

**After a load:** References to the source Contact use the ID of the Contact
generated for the Account. The loader skips the duplicate insert.

**To remove it:** No correction is needed. Keep the Contact row so the loader
can map its source ID.

## person-contact-differs

A Contact value differs from its Account mirror, or a populated Contact field
such as Phone or Description has no mirror. The warning lists affected fields
and sample rows.

**After a load:** The Account value wins. Contact-only values are lost.
Load reconciliation reports these populated, unmirrored fields as `load-gap`.

**To remove it:** Align mirrored values in both files. Preserve Contact-only
data in an appropriate Account field before clearing the Contact cells.

## person-account-missing

The loader could not find a person account for this Contact's AccountId.

**After a load:** The Contact row fails and its source ID remains unmapped.

**To remove it:** Include the matching Account row with IsPersonAccount set
to true and resolve any Account load errors.

## delta-conflict-kept

SalesCompel kept a local edit. Review the listed fields before retrying with overwrite.

## delta-conflict-overwritten

The delta replaced a local edit under the overwrite policy.

## delete-not-loaded

No loaded record matched the deletion. Check the base load for failures.

## delete-already-deleted

The record was already absent or in the recycle bin.

## delta-maybe-deleted

The record was missing from a full object copy. Check the source before deleting it.

## delta-deletions-incomplete

The source could not list all deletions. Review the gap before cutover.

## delta-user-not-updated

A field in the delta differs from the mapped user. The loader leaves the user
unchanged. Review the source row and apply any needed changes in Setup.

## delta-delete-invalid-target

The mapped ID belongs to a different object, the object has no table or
the record cannot go to the recycle bin. The deletion failed. Check the
object name in the deletion file and the ID mapping before retrying.
