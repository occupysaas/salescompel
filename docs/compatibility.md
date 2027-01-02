# Compatibility

What SalesCompel doesn't do yet comes first, so you can decide before you
commit to it. Each line names the record that has the details. A gap ID
such as G32-28 points to a row in that record's gap table.

SalesCompel is an early `0.x` preview for new teams and simple orgs. It is
not certified and doesn't claim 1:1 Salesforce compatibility. To see what
your own org would lose, run the [import dry run](migration/dry-run.md): its
report names every blocker for your data and metadata.

## Not in the first release

- **Apex.** Classes, triggers and tests are stored and come back on
  retrieve, but never run. A deploy's `testLevel` is accepted and runs no
  tests (G35-09, [dry-run code `apex-not-run`](migration/dry-run-codes.md#apex-not-run)).
- **Automation.** Case assignment rules are stored but never run. An imported
  active one becomes inactive, and the dry run reports it as a blocker. Flows,
  Lead assignment rules, duplicate and matching rules, Workflow Rules,
  processes (Process Builder) and approval processes run in part
  (see [What works](#what-works)). The others are on the
  [roadmap](superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md)
  after the first release.
- **Custom UI.** Lightning web components, Aura and Visualforce are stored
  but never render ([`custom-ui-not-run`](migration/dry-run-codes.md#custom-ui-not-run)).
- **Formula fields.** A formula field the engine accepts is calculated on
  every read; one it refuses is stored but not calculated
  ([`formula-not-live`](migration/dry-run-codes.md#formula-not-live),
  [record](compat/plan-61-formula-fields.md)). Default-value formulas apply
  on create; formulas read `$User`, `$Profile`, `$UserRole`,
  `$Organization` and `$System.OriginDateTime`; and `INCLUDES`, `REGEX`,
  `HYPERLINK`, `IMAGE`, `VLOOKUP` and `CURRENCYRATE` work where the
  documentation allows them. A formula that uses `GEOLOCATION` or
  `DISTANCE` (G64-12), `TIMEVALUE` or a Time default (G64-14), `$Setup` or
  `$Label` (G64-16), or `$Permission`, `$Api` or `$ObjectType` outside
  `VLOOKUP` (G64-17) is stored but not applied
  ([record](compat/plan-64-formula-functions-defaults.md)).
- **Service, contract and order objects.** Case, Contract, Order, Asset
  and the objects around them aren't modeled. Their data is reported as
  `object-absent` by the dry run.
- **Other APIs.** The Reports and Dashboards REST API (`/analytics`), the
  SOAP async API, and API versions other than 65.0
  (G43-01, G32-16, G32-28; records
  [43](compat/plan-43-reports-dashboards.md) and
  [32](compat/plan-32-bulk-api.md)).
- **SAML single sign-on** (G124-03,
  [record](compat/plan-124-openid-sign-in.md)). OpenID Connect sign-in
  [works](sign-in-providers.md).
- **Email beyond list email.** Open and click tracking, unsubscribe pages,
  campaign email, scheduled lists and the `ListEmail` objects (G52-03,
  [record](compat/plan-52-activity-email.md); G80-11, G80-13, G80-17,
  [record](compat/plan-80-email-deliverability.md)).

## Gaps you're likely to hit

- **Person accounts.** Enablement is permanent. Switching between business
  and person accounts, merging people and standard person duplicate rules
  are unsupported. [Load](migration/load.md#person-accounts) discards
  Contact-only values. [Plan 78](compat/plan-78-person-accounts.md#open-gaps)
  lists the assumptions still awaiting reference-org verification.

### Client APIs

- Only API version 65.0 is served. Pin your clients to it; `sf` defaults to
  a later version, so pass `--api-version 65.0` (G32-28,
  [record](compat/plan-32-bulk-api.md)).
- Request bodies over 1 MiB are refused, except Bulk API 2.0 uploads (up to
  100 MiB) and Metadata API deploys (G51-10,
  [record](compat/plan-51-composite-graph-batch.md)).
- SOQL: a parent with more than 2,000 child rows in a subquery, or a result
  of more than 50,000 rows, fails with `QUERY_TOO_COMPLICATED` instead of
  paging. Bulk API 2.0 query jobs have no such row limit. `TYPEOF`,
  `FOR REFERENCE` and `FOR UPDATE` are refused, as is `FOR VIEW` in a subquery, and fiscal periods equal calendar ones
  ([record](compat/plan-29-soql-engine.md)).
- SOSL: `WITH DIVISION`, `WITH SNIPPET`, `toLabel()`, `FORMAT()` and the `?`
  wildcard are refused or ignored, and accents aren't folded (G42-01 to
  G42-21, [record](compat/plan-42-list-views-search.md)).
- Bulk API 2.0: relationship columns by external ID aren't supported, and
  indexed standard fields such as `Contact.Email` aren't upsert keys
  (G32-22, G32-24). JSforce 3.11's `bulk2.query` mangles results longer
  than one page (G32-30). See the [record](compat/plan-32-bulk-api.md).
- Bulk API 1.0: PK chunking, binary attachments (`ZIP_*` payloads), the batch
  retry, line-ending and PK-chunking headers, and job listing aren't served;
  only API version 65.0 answers. Batches run on the 2.0 engine, so a
  batch's 10,000-record ceiling is the one enforced, and a 1.0 job's batches
  count toward the same daily Bulk limits. See the
  [record](compat/plan-91-bulk-api-1.md).
- Composite Batch refuses binary parts, and subrequests other than the core
  record and query calls answer 404 (G51-03, G51-04,
  [record](compat/plan-51-composite-graph-batch.md)).
- User Interface API: no batch writes, record defaults, idempotent or
  conditional writes, compact layouts, `Clone` mode or `Medium` and
  `Small` form factors: each answers 400 or 404, never an empty answer. A
  record's `childRelationships` is always empty, every picklist is answered
  as independent, and `displayValue` is set only for picklists (G99-01 to
  G99-14, [record](compat/plan-99-ui-api-records.md)).
- User Interface API lists: no `list-info` (list view info and writes) and
  no `related-list-count` (G100-01, G100-05). `where` and `searchTerm` on
  list records, a sort by more than one field on a list, a sort of the
  Recent list and a lookup `orderBy` answer 400, never an unfiltered or
  differently sorted list. No list or related-list preferences, favorites
  or `actions/*` resources: they answer 404. The full list is in the
  [record](compat/plan-100-ui-api-lists.md#gaps).
- Files can't be created with a multipart request; send JSON with a
  base64 body (G45-17, [record](compat/plan-45-data-load.md)).
- Lead assignment rules: once a Lead rule is active, every REST create
  **and update** that doesn't send `Sforce-Auto-Assign: FALSE` may change
  the lead's owner, because no header means `TRUE`, as the REST API
  documentation says (S2 in the record). This covers sObject
  writes, Composite, Collections, Tree, Graph and Batch. There's no "Do Not
  Reassign Owner" option, so a matching entry also reassigns on update
  (G76-05). Send `FALSE` from integrations that must keep the owner. Bulk
  jobs assign only with `assignmentRuleId`, and only on `insert` and
  `upsert`. The SOAP `AssignmentRuleHeader` isn't supported (G76-03), and a
  header inside a Composite subrequest's `httpHeaders` isn't supported
  (G76-07). A second save of the same lead in one Composite request or one
  Composite Graph graph, or by a flow during the save, runs no rule (G76-14,
  [record](compat/plan-76-lead-assignment-rules.md)).
- Many error messages are SalesCompel's own wording. Match on `errorCode`
  and the HTTP status, not the text (G33-12,
  [record](compat/plan-33-users-profiles-permissions.md)).

### Data model and fields

- An existing field's type, length, precision or scale can't be changed,
  and picklist values can't be removed or renamed (G35-10,
  [record](compat/plan-35-metadata-subset.md)).
- Rich text, encrypted text, location and Time fields keep their
  definition but no values ([`field-type-stored`](migration/dry-run-codes.md#field-type-stored)).
- Record types: the app uses the master record type only, `RecordType`
  isn't writable through the data API, and per-record-type picklist values
  and layouts aren't applied (G36-07, G35-04, G35-05).
- Activities: recurring events can't be created, events have no invitees,
  and reminders never fire (G40-01 to G40-03,
  [record](compat/plan-40-activities-notes.md)).
- Roll-up summary fields can't use relative date filters such as `TODAY`,
  or summarize a formula or another roll-up (G63-03, G63-04, G63-09,
  [record](compat/plan-63-rollup-summary-fields.md)).
- Multiple currencies: no dated exchange rates, the corporate currency
  can't be changed, report filters don't convert, and there's no currency
  setup page (G54-04, G54-06, G54-09, G54-14,
  [record](compat/plan-54-multi-currency.md)).

### Security and access

- Only some permissions are enforced. The rest are stored and grant
  nothing. Permission set groups, muting and licenses aren't modeled
  (G33-02, G33-03, [record](compat/plan-33-users-profiles-permissions.md)).
- Sharing: no queues, teams, restriction rules or
  criteria-based sharing rules, and custom objects have no manual shares.
  Where SalesCompel can't evaluate access, it denies it (G34-05, G34-11,
  G34-15, [record](compat/plan-34-sharing.md)).
- Territories (Enterprise Territory Management): members of an active territory
  and their role managers reach its accounts, and those of the territories
  below it, with the territory's levels for accounts, opportunities and
  contacts. Account assignment rules run on save and on demand, on
  Account's own fields only. Rules with comma lists are stored inactive.
  Imported placements become manual. Leads and opportunities have no territory,
  there are no forecasts by territory, activation is immediate, and the app
  doesn't edit the hierarchy. None of this was observed on an org (G82-01
  to G82-18, [record](compat/plan-82-territories.md#gaps)).
- A user created through the API has no password and gets no welcome email;
  an administrator sets the password with `salescompel user set-password`
  (G33-01, G33-11).
- Sign-in and API throttles are kept per server process, so several server
  processes multiply the limits (G48-03,
  [record](compat/plan-48-security-review.md)).
- Email template folders aren't shared: a template in a `Shared` or
  `Hidden` folder is visible only to administrators with View All Data or
  Modify All Data (G79-05).
- A file attached to a logged email is linked to it only when the sender
  owns the file (G79-11). The link gives no access: a user who reads the
  email sees the file only if they can read it some other way (G79-12,
  [record](compat/plan-79-email-templates.md)).

### Sales app

- No inline editing, no layout editor in the browser, and no compact
  layouts, quick actions or custom buttons (G36-06, G36-08, G36-09,
  [record](compat/plan-36-application-shell.md)).
- List views take up to 10 filters combined with AND, 15 columns and one
  sort key, and are shared only as Private or with everyone. No charts,
  Kanban or inline editing in lists (G42-31 to G42-35,
  [record](compat/plan-42-list-views-search.md)).
- Forecasts: opportunity revenue by close date, calendar month and single
  forecast category, up the role hierarchy, with quotas and one
  adjustment per manager per number. No quantity, product family, split or territory
  forecasts, no cumulative rollups, no owner adjustments, no custom fiscal
  years and no forecast permissions. The numbers are calculated when read.
  None of this was observed on an org (G81-01 to G81-15,
  [record](compat/plan-81-forecasting.md#gaps)).
- Opportunity stages are a fixed list, and the forecast category follows
  the stage (G38-01, G38-05, [record](compat/plan-38-opportunities.md)).
- Files and notes can't be uploaded or edited in the app; it lists them
  read-only (G45-06, [record](compat/plan-45-data-load.md)). The one
  exception is the email dialog, which uploads attachments of up to about
  750 KB each (G79-14, [record](compat/plan-79-email-templates.md)).
- Quotes have no PDF and can't be emailed (G53-02, G53-03,
  [record](compat/plan-53-quotes.md)).
- A test server restored from production data keeps each org's email
  access level, usually `all`, and mails real people: there is no sandbox
  type (G80-02). Lower the level first. `emailSimple` doesn't refuse a
  bounced or opted-out address; the app's dialog warns about a bounce
  (G80-06). List email has no permission of its own: Send Email is enough
  (G80-12, [record](compat/plan-80-email-deliverability.md)).
- The language you pick is kept in your browser, not on your user record
  (G36-12). Translations other than English haven't been reviewed by native
  speakers (G55-01, [record](compat/plan-55-translations.md)).

### Reports and dashboards

- No export to CSV or Excel, no scheduled runs and no subscriptions
  (G43-07 to G43-09).
- No matrix or joined reports, cross filters, bucket fields or report
  formulas (G43-10 to G43-14).
- Dates group by calendar quarter and year in UTC, not by fiscal period or
  the user's time zone (G43-03, G43-04).
- No dashboard filters or dynamic dashboards, and folders are only Private
  or Public (G43-18, G43-19, G43-22).
- A report with more than 2,000 groups fails and asks you to add filters
  (G43-42).

See the [record](compat/plan-43-reports-dashboards.md).

### Metadata and setup

- Metadata API: no quick deploy, `cancelDeploy`, `readMetadata`, the CRUD
  calls, or REST retrieve (G35-03,
  [record](compat/plan-35-metadata-subset.md)).
- A deploy of Apex, Lightning web components or static resources fails to
  parse; the import dry run handles them (G44-09,
  [record](compat/plan-44-dry-run-report.md)).
- Validation rules are managed by users with Modify All Data; there's no
  Customize Application permission. Rules don't run on lead conversion
  (G62-02, G62-03, [record](compat/plan-62-validation-rules.md)).
- Metadata API deploys and saves on the Validation Rules Setup page need the
  metadata worker running ([Deployment](deployment.md#metadata-worker)).
- Email templates arrive only through Metadata API deploys. `EmailTemplate`
  is read-only through REST, Composite, Collections and Bulk, and the app
  has no template editor. Templates deployed before Plan 79 must be
  deployed again (G79-06, G79-17,
  [record](compat/plan-79-email-templates.md)).
- Flows deploy and retrieve with numbered versions. An active autolaunched
  flow runs through the actions API: `GET /actions/custom/flow` lists the
  active flows, `GET /actions/custom/flow/{name}` describes one and `POST`
  invokes it with up to 2,000 inputs per call. Assignments, decisions,
  loops, formulas and text templates, Get, Create, Update and Delete
  Records, fault connectors and partial success work. Apex and
  every core action except Send Email don't run, and activating a flow that
  uses them is refused: it stays inactive and its deploy carries a Warning. So
  is one whose `runInMode` is `UserMode` (API 68.0, G10). A flow can have more
  than 50 versions (G11). A version can't be deleted or replaced while saved
  screen-flow runs (paused or in progress) still use it, and there is no
  forced delete (G12). All
  inputs of a call share one transaction and the governor limits of Plan 65;
  a step guard stands in for the CPU limit and a heap guard for the 215 MB
  per interview. Retrieve returns the deployed
  files unchanged, so they may still say `Active`; Setup → Flows,
  `FlowDefinitionView` and `FlowVersionView` show the real state. The Tooling
  API flow objects aren't served (G6; G10 to G12 are in the same [record](compat/plan-66-flow-storage-activation.md);
  gaps G67-01 to G67-25, [record](compat/plan-67-flow-runtime.md)).
- Active before-save record-triggered flows run on every create and update
  path, including bulk writes, and on a master whose roll-up changed, where
  what they set is stored.
  A Custom Error element fails the record with its messages
  (`FIELD_CUSTOM_VALIDATION_EXCEPTION`). Activation refuses whole-record
  assignments and assignments to non-updateable fields. Flows without a trigger order use deployment
  time. A lookup in a loop is charged once per chunk across all passes at
  the same save depth for that flow version and element. The non-limit fault
  message is inferred, fault messages omit the Error ID, and other rows in
  a failed batch receive the unit's limit error. A formula field of `$Record`
  reads as null in a before-save flow (G68-01 to G68-10,
  [record](compat/plan-68-before-save-flows.md)).
- Active after-save record-triggered flows run on the same write paths.
  Data loads skip both kinds of flow, and roll-up master saves skip after-save
  flows. A Custom Error
  rolls back the save. DML in a loop costs one statement per chunk.
  The non-row fault code and the Delete Records fault wording are inferred.
  Roll-ups run on a second save. An unchanged update on `$Record` issues no
  save. Later flows see an earlier flow's self-update through Get Records
  only (G69-01 to G69-08, [record](compat/plan-69-after-save-flows.md#gaps)).
- A Custom Error message can show any field its author named, even one the
  person saving can't read. The app shows its generic error banner instead of
  the message. Screen flows, before-delete flows, processes and scheduled paths
  refuse the element, and translated messages aren't supported. A before-save Custom
  Error stops the save at once, so no validation errors are added. With
  Collections `allOrNone` true, rows after an after-save Custom Error still
  run before the whole request rolls back. The 255-character limit applies to
  the message as written. A record's second save in one request skips flows,
  so a Custom Error doesn't guard it; a validation rule does (G86-06, G86-08
  to G86-10, G86-12 to G86-15,
  [record](compat/plan-86-flow-custom-errors.md#gaps)).
- Active before-delete record-triggered flows run before a record is
  deleted, on REST, Collections, Composite and Bulk deletes. `$Record` is
  read-only and their other elements work as in an after-save flow. A record
  deleted with its parent runs no flow of its own. None of this was observed
  on an org: the element set, the failure message, cascades and a flow that
  deletes its own record are inferred (G87-01 to G87-10,
  [record](compat/plan-87-delete-triggered-flows.md#gaps)).
- Scheduled paths on after-save flows and schedule-triggered flows (Once,
  Daily, Weekly, in the org's time zone) run from scheduler workers that
  `serve` starts (`--scheduler-workers`, default 1). Scheduled work is stored
  with the save that queues it, survives restarts, runs once per item, and
  runs late after downtime; a missed schedule runs once. Paths run as the
  user who saved the record and schedules as the flow's deploying user;
  failed interviews retry five times and show on the flow's Setup page
  (G70-01 to G70-14, [record](compat/plan-70-scheduled-flows.md#gaps)).
- Subflows and the Send Email action (`emailSimple`) run in every active flow
  except before-save flows, where Salesforce doesn't allow them either. A
  subflow shares its parent's transaction and limits, and a failed subflow
  fails its parent. These core actions are refused at activation: email alerts
  (`emailAlert`), Chatter posts (`chatterPost`), custom notifications
  (`customNotificationAction`), quick actions (`quickAction`) and
  `createTask`, submit for approval (`submit`), Apex actions, external
  services and every other type. An outbound message (`outboundMessage`) runs
  only in an after-save flow, its scheduled and its asynchronous paths. Send
  Email refuses templates, attachments,
  threading tokens and any sender but the running user (G71-01 to G71-16,
  [record](compat/plan-71-subflows-actions.md#gaps)).
- Screen flows run in a window in the app, from a record page's Run flow menu
  or the address `#/flow/<name>`. A person can pause a run, resume it from
  Paused flows and go back with Previous. A run belongs to one person, is kept
  for 24 hours while running and 90 days while paused, and asks before it
  closes. A link to a flow starts it, so the elements before the first screen
  run each time someone opens the link. Password, name, address, file upload
  and data table components, sections with columns, choices with their own
  input, fields bound to a record's fields and custom components are refused,
  as is `WasSet`. Typed text and record values show as plain text in display
  text and choice labels, and Finish closes the window instead of starting
  the flow again. Screens with `allowFinish` or `showFooter` set to false are
  refused. A visibility rule's comparison value can be read in the browser
  ([what a rule shows](compat/plan-72-screen-flows.md#what-a-visibility-rule-shows-the-browser)).
  Quick actions can't launch a flow, and screen flows can't
  be subflows (G72-01 to G72-24,
  [record](compat/plan-72-screen-flows.md#gaps)).
- Email from a flow is sent after the save commits. It needs
  `SALESCOMPEL_SMTP_URL` and a running mail worker, which `serve` starts
  (`--mail-workers`, default 1). Without the URL, the Send Email action fails.
  Without a worker, the mail waits. It counts toward the daily single-email
  allowance ([Deployment](deployment.md#mail-workers)).
- A flow run that fails without a fault path is listed in Setup → Failed flow
  interviews for 30 days, at most 10,000 entries per tenant. An error email
  goes to the user who deployed the flow version, or to the addresses set on
  that page, at most 10 an hour for each version. It doesn't list every
  element the flow ran (G71-14).
- A Lead assignment rule deployed active is stored inactive when SalesCompel
  can't run it, for example when an assignee isn't a user yet; the deploy
  carries a Warning. Load the users, then activate it in Setup → Assignment
  rules. Setup can't create or edit rules, and Case rules aren't run
  (G76-10, G76-04, [record](compat/plan-76-lead-assignment-rules.md)).
- Workflow email alerts don't run yet. Flow actions, Knowledge publishing and
  tasks for a role or a team don't run either, and nobody is notified of an assigned task. A rule runs
  without such an action, and the deploy, Setup and the dry run name it. A
  rule left with no action that can run is stored inactive with a Warning. Setup
  can't create or edit rules (G73-01 to G73-18,
  [record](compat/plan-73-workflow-rules.md#gaps)).
- Outbound messages are sent by workers that `serve` starts
  (`--outbound-workers`, default 2), only to public addresses over `https`
  unless the operator opens others. Messages that were stored before an
  upgrade, or that an import creates or gives another endpoint, other fields or
  another user, are off until an administrator turns them on in Setup →
  Outbound messages. Approval processes don't send them, no
  session ID is sent, and the Send Outbound Messages permission doesn't exist
  here (G98-01 to G98-09,
  [record](compat/plan-98-outbound-messages.md#gaps)).
- Workflow time triggers need a scheduler worker, which `serve` starts
  (`--scheduler-workers`, default 1). Without one, delayed actions wait. They
  run as the user whose save queued them, or else as the user who deployed the
  rule (G73-05). Rules don't run on data loads or lead conversion (G73-07).
- A process runs only when every one of its elements can run. Otherwise it is
  stored inactive, and the deploy, Setup → Flows and the dry run give the
  reasons. Email alerts, Apex, Chatter
  posts, approvals, custom notifications, quick actions and Quip keep it
  inactive. So do org-wide values such as `$User` and `$Label`, lookups with
  several possible objects, and scheduled actions inside a process that other
  processes launch. Processes started by a platform event don't run.
  Processes don't run on data loads or roll-up master saves. Setup can't
  create or edit them (G74-01 to G74-13,
  [record](compat/plan-74-process-builder.md#gaps)).
- A process's scheduled actions need a scheduler worker, as above. They run
  under the version that queued them, also after the process is deactivated.
  A version can't be deleted or replaced while it has actions that haven't
  run. An edit that moves an action while the worker holds its lock can be
  missed. Cancellations are recorded for the next worker transaction (G74-09).
- Named and External Credentials: no per-user principals (G104-01); the
  `AwsSv4`, `Jwt` and `JwtExchange` protocols, the OAuth browser flow and
  legacy OAuth are refused on deploy (G104-02); no certificates or private
  endpoints (G104-04, G104-05); no outgoing proxy (G104-11). Only flows send
  callouts (Plan 105); Apex doesn't run (G104-10). Setup asks for Modify All
  Data instead of Salesforce's own permissions (G104-14). The full list is in
  the [record](compat/plan-104-named-credentials-callouts.md#gaps).
- External Services: `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks,
  binary bodies and the any-type schema are refused by name (G105-01); no Apex
  use, no agent, bot or OmniStudio actions and no REST `actions` resources
  (G105-02); `systemVersion` 1 to 8 behave as 9 (G105-03). A registration made
  in Setup retrieves as OpenAPI 3.2, which Salesforce rejects (G105-05).
  A callout runs only in a flow started over REST, a screen flow or a queued or
  scheduled path; elsewhere, and after a write in the same transaction (there
  is no Pause), the action faults (G105-06, G105-08). Queued callouts are at
  least once (G105-10). Server URLs with variables are refused (G105-11). The
  full list is in the [record](compat/plan-105-external-services.md#gaps).

### Migration

- Formula values and fields without a column are dropped on import (see
  above).
- Connected extraction reads data through REST only and can't name fields
  and rows hidden from the extracting user (G47-12, G47-13,
  [record](compat/plan-47-connected-extraction.md)).
- A delta extraction lists deletions only as far back as the source does
  (about 15 days in Salesforce) and says which objects that leaves
  incomplete. A resumed extraction reads the interrupted object again
  (G83-03, G83-06, [record](compat/plan-83-delta-extraction.md)).
- A cutover rehearsal runs in a staging tenant whose flows and email are off,
  so it doesn't show what those would do (G85-01,
  [record](compat/plan-85-cutover-rehearsal.md)).
- A delta load keeps local edits unless you choose `--on-conflict overwrite`.
  It cannot merge individual fields. It reports changes to mapped users
  and possible deletions from full copies for manual review. Failed delta
  rows can't be retried, and a full rerun of the base stops the chain.
  Some load writes can cause false conflicts. A load can miss concurrent
  child creation or edits to quotes and person contacts
  (G84-01 to G84-04, G84-16 to G84-23,
  [record](compat/plan-84-delta-load.md#gaps)).
- An export leaves out the recycle bin and earlier load runs. Reconcile
  compares records and files, not permissions, sharing or reports (G46-02
  to G46-04, [record](compat/plan-46-reconciliation-export.md)).

## Stored, not enforced

SalesCompel accepts these, keeps them and returns them on retrieve, so
tools and later releases can use them, but they have no effect today.
Where one would grant access, SalesCompel denies it instead. Sign-in
restrictions are the exception, and the first item below.

- **Sign-in restrictions:** login IP ranges, login hours, login flows and
  session settings. Users can sign in more broadly than in Salesforce
  ([`login-restriction-not-enforced`](migration/dry-run-codes.md#login-restriction-not-enforced)).
- **Imported sharing:** sharing rules, groups, role metadata files and
  territories of the original territory management from an import. Roles in the
  data (`UserRole.csv`) are created and enforced. Enterprise Territory
  Management is loaded and, once its model is activated, enforced. Users see fewer records until you set up SalesCompel's own
  ([`security-not-enforced`](migration/dry-run-codes.md#security-not-enforced)).
- **Permissions** that aren't enforced, such as tab settings and Apex
  access (G33-02,
  [`permission-stored`](migration/dry-run-codes.md#permission-stored)), the
  Transfer Record permission (G34-18) and a group's `DoesIncludeBosses`
  (G34-06).
- **Code and automation:** Apex, custom UI, unsupported flow types,
  processes with an element that can't run, Case assignment rules, and
  duplicate rules with conditions (`duplicateRuleFilter`, G77-10).
- **Workflow rules, in part:** email alerts and the other actions that don't
  run, also an outbound message with a field that can't be sent, are stored and
  come back on retrieve
  ([`workflow-action-not-run`](migration/dry-run-codes.md#workflow-action-not-run),
  G73-01 to G73-04, [record](compat/plan-73-workflow-rules.md#gaps)).
- **Approval processes, in part:** queue and hierarchy approvers aren't
  assigned, email alerts and outbound messages don't run (G98-01), portal
  submitters match nobody, and
  delegates, approval emails and `ProcessInstanceNode` are not modelled. A
  process that can't run is stored inactive. Approval history is not migrated
  (G75-01 to G75-13, [record](compat/plan-75-approval-processes.md#gaps)).
- **Lead assignment rules, in part:** a rule that assigns to a queue is
  stored inactive and can't be activated (G76-01). An entry's notification
  email (`template`) and `notifyCcRecipients` are stored but no email is
  sent; the deploy warns about both only for the rule declared active, and
  the dry run about that rule's template
  ([`assignment-email-not-sent`](migration/dry-run-codes.md#assignment-email-not-sent),
  G76-02, [record](compat/plan-76-lead-assignment-rules.md)).
- **Flows:** every deployed `Flow` version and `FlowDefinition` file is
  kept and listed in Setup → Flows and in the read-only `FlowDefinitionView`
  and `FlowVersionView`. Active autolaunched flows run through the actions
  API. Active before- and after-save flows run on every create and update path.
  Scheduled paths and schedule-triggered flows run from the scheduler
  workers. Subflows and the Send Email action run in them, except before
  save. Before-delete flows run when a record is deleted. Screen flows run in
  the app. Other core actions and Apex don't run (see above). The dry run names, for each flow, the parts
  that can't run ([`flow-inactive`](migration/dry-run-codes.md#flow-inactive),
  [`flow-stored`](migration/dry-run-codes.md#flow-stored),
  [record](compat/plan-66-flow-storage-activation.md),
  [Plan 67](compat/plan-67-flow-runtime.md)).
- **Formula fields**
  ([`formula-not-live`](migration/dry-run-codes.md#formula-not-live)),
  roll-ups SalesCompel doesn't calculate (G63-03, G63-04, G63-09, G63-23,
  [`rollup-not-live`](migration/dry-run-codes.md#rollup-not-live)) and
  fields without a column
  ([`field-type-stored`](migration/dry-run-codes.md#field-type-stored)).
- **Validation rules** that use `$Setup` or `$Label` (G64-16), or
  `$Permission`, `$Api` or `$ObjectType` outside `VLOOKUP` (G64-17), that sit on
  objects SalesCompel doesn't model, such as Case (G62-19), or that sit on
  setup objects such as User (G62-22). Rules that use `$User`, `$Profile`,
  `$UserRole`, `$Organization` or `$System.OriginDateTime` are enforced
  (G62-01, [record](compat/plan-64-formula-functions-defaults.md)).
- **Record type settings:** picklist values per record type and layout
  assignments (G35-04).
- **Activity fields:** reminders and recurrence (G40-01, G40-03).
- **File and email flags:** `Attachment.IsPrivate` (G45-21), sharing types
  on file links beyond the stored value (G45-09), and `EmailMessage`
  `IsOpened` (G52-03). `IsBounced` needs a bounce
  mailbox, except for an email with large attachments that the relay refuses
  (D80-14, [record](compat/plan-80-email-deliverability.md)).
- **Email templates:** Lightning and Visualforce templates are stored and
  returned on retrieve but never sent. Letterheads aren't applied and
  template attachments aren't sent. Folder sharing (`sharedTo`) isn't
  applied, so a template in a `Shared` or `Hidden` folder is visible to
  administrators only (G79-01 to G79-05,
  [`email-template-not-sent`](migration/dry-run-codes.md#email-template-not-sent),
  [`email-template-partial`](migration/dry-run-codes.md#email-template-partial),
  [`email-folder-admins-only`](migration/dry-run-codes.md#email-folder-admins-only)).
- **Locale formatting:** a user's locale is stored, but the app doesn't
  format numbers and dates by it (G33-07).
- **Presentation, configuration and settings:** imported list views,
  layouts, tabs, apps, reports, dashboards, letterheads, labels,
  translations, value sets, quick actions, paths, record types, queues and
  `*Settings` files
  ([`presentation-stored`](migration/dry-run-codes.md#presentation-stored),
  [`config-stored`](migration/dry-run-codes.md#config-stored),
  [`settings-stored`](migration/dry-run-codes.md#settings-stored), G35-08).
- **Integrations:** custom metadata records, external data sources,
  connected apps and auth providers
  ([`integration-not-run`](migration/dry-run-codes.md#integration-not-run)).
  Named and External Credentials deploy into their own tables; a part they
  refuse is
  [`credential-part-unsupported`](migration/dry-run-codes.md#credential-part-unsupported),
  and secrets to enter in Setup are
  [`credential-secrets-needed`](migration/dry-run-codes.md#credential-secrets-needed)
  (Plan 104). External Service registrations are converted
  ([`external-service-converted`](migration/dry-run-codes.md#external-service-converted))
  or blocked
  ([`external-service-blocked`](migration/dry-run-codes.md#external-service-blocked),
  Plan 105). Remote site settings are stored
  ([`config-stored`](migration/dry-run-codes.md#config-stored)).

## What works

Enable [person accounts](compat/plan-78-person-accounts.md) once per tenant
with `salescompel person-accounts enable --tenant <id>`. Supply LastName and
set RecordTypeId to the person record type unless it is already your default
for Account. Edit the Account to update its linked
Contact. Use PersonContactId for campaign members and contact roles.
A lead without a company can convert to a person account. The app opens
the Account from person Contact links.

Since Plan 65, a detail write can fail on its master's validation rule
(G63-08 closed). Saves prepare the row, run before-save slots and system
hooks, validate, check duplicates, store the row, then run after-save
hooks and automation slots before roll-ups and sharing. Each changed
master saves once per chunk against its final total: a Collections request,
a Composite subrequest or 200 Bulk rows. In partial-success Collections, each
row that changed a failing master receives its error. These match
observations on a reference org; Composite collation is not implemented
(G65-09).
Data loads defer roll-ups and skip the master save.

Automation explicitly selects user or system mode. User mode checks access
and sharing, and both modes enforce validation rules. Only automation work
counts toward the limits of 100 queries (200 in a Bulk chunk), 50,000
query rows, 150 DML statements and 10,000 DML rows per unit. Nested saves
have a depth limit of 16. A limit error rolls back the transaction unit or bulk chunk.
[Order of execution, chunk boundaries and evidence](compat/plan-65-order-of-execution.md).

- **Sign-in and clients:** OAuth web server, JWT bearer, client credentials
  and refresh flows, for unmodified `sf`, JSforce and simple-salesforce
  ([record](compat/plan-26-oauth-login.md)).
- **Records and queries:** REST CRUD and upsert, SOQL with relationships,
  aggregates and paging, SOSL, the recycle bin, Composite, sObject
  Collections, Tree, Graph and Batch, and Bulk API 2.0 and 1.0
  ([SOQL](compat/plan-29-soql-engine.md),
  [lifecycle](compat/plan-30-record-lifecycle.md),
  [Collections](compat/plan-31-composite-collections.md),
  [Bulk](compat/plan-32-bulk-api.md),
  [Bulk 1.0](compat/plan-91-bulk-api-1.md),
  [Graph and Batch](compat/plan-51-composite-graph-batch.md),
  [Tree](compat/plan-56-composite-tree.md)).
- **User Interface API:** object info, picklist values by record type,
  `Full` layouts in `View`, `Edit` and `Create` mode, records one at a time
  or in batches, `record-ui`, and creating, updating and deleting records
  under `/services/data/v65.0/ui-api/`, with the access rules and the write
  path of REST ([record](compat/plan-99-ui-api-records.md)). List records,
  list views and the Recent lists, related lists and lookup suggestions,
  with only the rows the caller can read, by REST's access rules
  ([record](compat/plan-100-ui-api-lists.md)).
- **GraphQL reads:** `/services/data/v65.0/graphql` answers the read-side
  `uiapi` query: records with filters, ordering, paging, parent and child
  relationships, counts and numeric aggregates, object info and
  introspection, as the caller through the SOQL engine. Mutations are not
  supported, and exact Salesforce schema names are unverified
  ([record](compat/plan-101-graphql-api.md)).
- **Custom data:** custom objects and fields of the common types
  ([schema](compat/plan-27-dynamic-schema.md),
  [field types](compat/plan-28-field-types.md)), validation rules
  ([record](compat/plan-62-validation-rules.md)), formula fields
  ([record](compat/plan-61-formula-fields.md)) and roll-up summary fields
  ([record](compat/plan-63-rollup-summary-fields.md)).
- **Access:** users, profiles and permission sets, field-level security,
  org-wide defaults, the role hierarchy and manual sharing
  ([users](compat/plan-33-users-profiles-permissions.md),
  [sharing](compat/plan-34-sharing.md),
  [security review](compat/plan-48-security-review.md)).
- **Sales app:** leads and conversion, accounts with hierarchy, contacts,
  opportunities, products and price books, quotes, campaigns, tasks,
  events, notes and single emails, list views, search and recently viewed,
  reports and dashboards, multiple currencies, in English, French, German,
  Brazilian Portuguese and Hebrew
  ([app shell](compat/plan-36-application-shell.md),
  [leads](compat/plan-37-leads-conversion.md),
  [opportunities](compat/plan-38-opportunities.md),
  [products](compat/plan-39-products-price-books.md),
  [activities](compat/plan-40-activities-notes.md),
  [campaigns](compat/plan-41-campaigns.md),
  [list views](compat/plan-42-list-views-search.md),
  [reports](compat/plan-43-reports-dashboards.md),
  [email](compat/plan-52-activity-email.md),
  [quotes](compat/plan-53-quotes.md),
  [currencies](compat/plan-54-multi-currency.md),
  [account hierarchy](compat/plan-57-account-hierarchy.md),
  [recently viewed](compat/plan-58-recently-viewed.md),
  [translations](compat/plan-55-translations.md)).
- **Flows:** autolaunched flows through the actions API, before-save,
  after-save and before-delete flows, scheduled paths, schedule-triggered flows
  and screen flows in the app, with subflows, Send Email and Custom Error
  elements ([before save](compat/plan-68-before-save-flows.md),
  [after save](compat/plan-69-after-save-flows.md),
  [scheduled](compat/plan-70-scheduled-flows.md),
  [screen flows](compat/plan-72-screen-flows.md)). Setup → Flows says why a flow
  can't run.
- **Duplicate and matching rules:** active rules run on create and update,
  including the standard Account, Contact and Lead rules, which are on in every
  organization. A save they stop answers `DUPLICATES_DETECTED`. To save anyway
  after an alert, send `Sforce-Duplicate-Rule-Header: allowSave=true`; a block
  can't be overridden. Data loads don't run them
  ([record](compat/plan-77-duplicate-rules.md)).
- **Forecasts and territories:** collaborative forecasts with quotas and
  adjustments, and Enterprise Territory Management
  ([forecasts](compat/plan-81-forecasting.md),
  [territories](compat/plan-82-territories.md)).
- **Lead assignment rules:** `Lead.assignmentRules` deploys and retrieves
  (retrieve shows each rule's real active state), a rule activates on deploy
  or in Setup → Assignment rules when SalesCompel can run it, and the active
  rule sets the owner after the after triggers. REST writes follow
  `Sforce-Auto-Assign` (absent or `TRUE`, `FALSE`, or the active rule's ID), Bulk API
  2.0 Lead `insert` and `upsert` jobs follow `assignmentRuleId` (the active rule only), and the
  app's Lead form offers a checkbox to run the rule; other app saves don't
  assign. `AssignmentRule` is queryable read-only
  ([record](compat/plan-76-lead-assignment-rules.md)).
- **Email templates and attachments:** Classic text, HTML and custom HTML
  templates with `{!Object.Field}` merge fields, in `emailSimple` and in
  the app's email dialog on Contact and Lead pages, and attachments of
  files the sender can read, up to 10 files and 25 MB. Above 3 MiB a mail
  worker sends the email after the request, so a failed delivery shows on the
  logged email and not in the response. A merge shows only
  what the sender can read: a field hidden from the sender merges blank,
  and a recipient the sender can't read refuses the send. A template in a
  `Shared` or `Hidden` folder is visible to administrators only
  ([record](compat/plan-79-email-templates.md)).
- **Email deliverability and list email:** each org has an email access
  level (`none`, `system`, `all`), checked when mail is queued and again
  before each delivery, set in Setup or with `org set`. With a bounce
  mailbox set up (see [deployment](deployment.md#email-access-level-and-bounces)),
  tracked mail leaves with a one-time return address; a bounce sets
  `IsBounced` on the logged email, and a hard bounce sets `EmailBouncedDate`
  and `EmailBouncedReason` on the Contact or Lead, and the email dialog warns
  before mail goes to that address. Contact and Lead have
  `HasOptedOutOfEmail`. A user with Send Email sends one Classic template to
  up to 200 Contacts or Leads chosen in a list view, one message each,
  logged, at most once per person, within `MassEmail`: 5,000 addresses per
  UTC day ([record](compat/plan-80-email-deliverability.md)).
- **Workflow rules:** active rules run on every create and update through the
  API, Bulk jobs and the app, and when a roll-up changes their record. They update fields of
  the record or its master, re-evaluate rules, create tasks, send outbound
  messages, and queue the actions of time triggers. On any object, `RecordTypeId` criteria compare
  comma-separated IDs (15 or 18 characters), developer names and labels without
  regard to case or surrounding spaces. `equals` matches any entry and `notEqual`
  matches none (assumed, D73-09). `Workflow` files deploy by merging; single rules, field
  updates and tasks can be retrieved and deleted. Setup → Workflow rules shows
  each rule, what it can't run and its scheduled work, and turns rules on and
  off ([record](compat/plan-73-workflow-rules.md)).
- **Outbound messages:** `WorkflowOutboundMessage` metadata deploys, retrieves
  and deletes, and each message has a WSDL for the endpoint that receives it.
  Workflow rules and after-save flows queue a message in the save's own
  transaction, time triggers and later paths when they are due. A worker then sends the record's current values as
  a SOAP notification, with the access of the message's user, and repeats it for
  up to 24 hours until the endpoint acknowledges it. A message can arrive more
  than once. Setup → Outbound messages turns each message on or off and shows,
  retries and deletes what waits or has failed
  ([Deployment](deployment.md#outbound-message-workers),
  [record](compat/plan-98-outbound-messages.md)).
- **Approval processes:** deployed processes run through REST
  `process/approvals` (submit, approve, reject, recall), with sequential steps,
  unanimous or first-response approvers (users, a user lookup field or the
  submitter's choice), entry and step criteria, and field updates and tasks as
  actions. Approval locks cover direct edits, deletes and lead conversion.
  Submit a person account using its Account ID. While locked, even admins
  cannot edit the pair or convert leads into it. Approval field updates
  still mirror to its Contact. Undelete restores the pair without approval history.
  Opportunity products can still change a locked opportunity’s amount. Approval
  history is queryable with the record's sharing, a work item is reassigned by
  updating `ActorId`, and the app has Submit, Approve, Reject and Recall, an
  Approval History panel and Home's Items to Approve
  ([record](compat/plan-75-approval-processes.md)).
- **Processes (Process Builder):** active processes run on creates and, if
  they are set to, updates through the API, Bulk jobs and the app, after
  workflow rules and before after-save flows. They create and update records,
  launch flows and other processes, send simple email, read fields of related
  records, and queue scheduled actions that follow the record's dates. The
  option to evaluate a record several times in one transaction works. Setup →
  Flows lists them as processes, with their scheduled work, and turns them on
  and off ([record](compat/plan-74-process-builder.md)).
- **Named and External Credentials:** they deploy, retrieve and delete
  through the Metadata API, and Setup → Named Credentials creates and edits
  them; both need Modify All Data. Built are current Named Credentials whose
  External Credential uses `NoAuthentication`, `Basic`, `Custom` or `Oauth`
  client credentials with named principals, and legacy ones with an
  `Anonymous` or `NamedUser` principal and no authentication or a password
  (D104-16). A user may use a principal through a permission set or the
  profile. Secrets are encrypted with the operator's key, are never retrieved
  or returned, and show in Setup only as Set or Not set. A principal's
  secrets are not metadata, so enter them in Setup after a deploy; only a
  legacy password can come in a deploy. Flows send callouts through a
  credential with External Service actions (below). A callout
  reaches only public addresses over `https`, unless the operator opens a
  host or range with `SALESCOMPEL_CALLOUT_ALLOW`
  ([Deployment](deployment.md#credential-keys-and-callouts),
  [record](compat/plan-104-named-credentials-callouts.md)).
- **External Services:** `ExternalServiceRegistration` metadata deploys,
  retrieves (the original schema byte for byte) and deletes, and Setup →
  External Services lists, creates and edits registrations and HTTP Callouts,
  with Modify All Data. OpenAPI 2.0 and 3.0 documents in JSON or YAML, and
  native 3.2, are converted to one stored OpenAPI 3.2 document; a construct
  that can't be converted blocks the registration by name, and the dry run
  reports `external-service-converted` or `external-service-blocked`. Flows
  call an operation as an External Service action, with Apex-defined
  variables for its typed inputs and outputs; an HTTP Callout made in Setup
  from sample JSON is one such registration. Callouts run with no database
  transaction held, 120 s each within the interview's budget, and send
  generated headers and bodies as they are, never with merge fields filled in
  (all assumed or documented, none observed;
  [record](compat/plan-105-external-services.md)).
- **Metadata API:** deploy and retrieve of objects, fields, layouts and
  validation rules. Profiles, permission sets and record types deploy and
  retrieve too, but are only partly applied: see
  [Stored, not enforced](#stored-not-enforced)
  ([record](compat/plan-35-metadata-subset.md)).
- **Migration:** the import dry run, data and file loads, reconciliation,
  export and connected extraction. Extraction, dry run, load and
  reconciliation also take only what changed since an earlier bundle
  ([Migrating from Salesforce](migrating-from-salesforce.md)).

## Keeping this page right

Every plan that closes or adds a gap updates this page in its documentation
step. Found a gap that isn't listed? Open an
[issue](https://github.com/occupysaas/salescompel/issues).

Last reviewed 2026-12-22.
