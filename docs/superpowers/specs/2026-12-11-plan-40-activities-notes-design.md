# Plan 40 — Activities and notes: design

Issue: [#30](https://github.com/occupysaas/salescompel/issues/30).
Brief: [plan-40-activities-notes.md](../../paths/plan-40-activities-notes.md).
Roadmap: §3, Plan 40.

## Intent

Sales teams log calls, plan follow-ups and keep notes against the records
they work. Without `Task`, `Event` and `Note`, a migrated org loses its
activity history and the app has no way to record the next step on a deal.
Plan 40 is also the last plan blocking the release track (Plan 48 needs
30–47), and Plan 52 (outbound email) logs each sent email as an activity, so
it builds on this.

Success: an unmodified client (JSforce, the `sf` CLI, Data Loader-style
tools) can create, query, update and delete tasks, events and classic notes
with the same rules and errors Salesforce gives, including `Who.Name`,
`What.Name` and `What.Type`; and a user can see and add activities on a
record page.

## Goals

- `Task` (00T), `Event` (00U) and classic `Note` (002) in the catalog, with
  storage, describe, REST CRUD, SOQL, composite, bulk and data load support
  that every catalog object already gets.
- Polymorphic `WhoId` (Contact or Lead) and `WhatId` (any object that allows
  activities), with the observed validation, derived `AccountId`, and
  `Who.*` / `What.*` traversal limited to the fields every target has.
- `Note.ParentId` polymorphic over record objects.
- Record-page **Open Activities** and **Activity History** lists with
  **New Task**, **Log a Call** and **New Event**, on Account, Contact, Lead,
  Opportunity and Campaign. Classic notes join Notes & Attachments.
- Campaign as a `WhatId` target (brief, "Campaign activities").

## Non-goals (recorded gaps)

- Recurring tasks and events (`IsRecurrence*`, `Recurrence*` fields describe
  and store but aren't expanded; setting `IsRecurrence` true is refused, see
  below).
- Invitees and shared activities (`EventRelation`, `TaskRelation`,
  `TaskWhoRelation`, `EventWhoRelation`); `WhoCount`/`WhatCount` are 0 or 1.
- Reminders (stored, never fire).
- `TYPEOF` (still parsed, still refused at bind).
- `OpenActivities` / `ActivityHistories` as SOQL child relationships (the UI
  queries `Task` and `Event` directly).
- A `ContentNote` SOQL/REST object (Plan 45's gap stands; enhanced notes stay
  readable as ContentVersion and in the app).
- Archived activities (`IsArchived` is always false), calendars, `Calendar`
  as an event owner, `Group` (queue) as a task owner.
- Sending email: Plan 52.

## Anti-goals

- No duplicate name store that writes, loads, renames and undeletes must keep
  in sync.
- No traversal that leaks a record's name to a user who can't read that
  record.
- No change to how existing objects' lookups compile.

## Observed behavior (Task 1, 2026-12-11)

Probed on the reference trial org (Base Edition, v65.0 REST, administrator
session) under `CLEAN_ROOM.md`. All probe records were deleted. The full
record goes to `docs/compat/plan-40-activities-notes.md`.

- **Task** fields: `WhoId` (Contact|Lead, relationship `Who`), `WhatId`
  (relationship `What`), `Subject` (combobox, 255), `ActivityDate`, `Status`
  (picklist, required, default `Not Started`; values Not Started, In
  Progress, Completed, Waiting on someone else, Deferred; **not restricted**),
  `Priority` (required, default Normal; High, Normal, Low), `IsHighPriority`
  (ro), `OwnerId` (User|Group, required), `Description`, `AccountId` (ro),
  `IsClosed` (ro), `CompletedDateTime` (ro), `CallDurationInSeconds`,
  `CallType` (Internal, Inbound, Outbound), `CallDisposition`, `CallObject`,
  `ReminderDateTime`, `IsReminderSet`, recurrence fields, `TaskSubtype` (Task,
  Email, ListEmail, Cadence, Call, LinkedIn), `WhoCount`, `WhatCount`,
  `IsArchived`, audit fields.
- **Event** fields: as Task for Who/What/Subject/Description/AccountId/Owner,
  plus `Location`, `IsAllDayEvent`, `ActivityDateTime`, `ActivityDate`,
  `DurationInMinutes`, `StartDateTime`, `EndDateTime`, `EndDate` (ro),
  `IsPrivate`, `ShowAs` (Busy*, OutOfOffice, Free), `IsChild`,
  `IsGroupEvent`, `GroupEventType` (ro), `EventSubtype` (Event), reminder and
  recurrence fields.
- **Note** fields: `ParentId` (required, polymorphic, relationship `Parent`),
  `Title` (required), `IsPrivate`, `Body` (textarea), `OwnerId` (User), audit
  fields. `Account.Notes` and `Account.NotesAndAttachments` list it.
- Lead in `WhoId` with any `WhatId`: `FIELD_INTEGRITY_EXCEPTION`, "field
  integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID:
  1)", fields `[WhoId, WhatId]`.
- `WhatId` of a non-target type: `FIELD_INTEGRITY_EXCEPTION`, "Related To ID:
  id value of incorrect type: <id>", field `WhatId`. `WhoId` likewise: "Name
  ID: id value of incorrect type: <id>", field `WhoId`.
- Task with no Subject is accepted. Status `Completed` sets `IsClosed` and
  `CompletedDateTime` (now); an unknown status is stored, `IsClosed` false.
- `AccountId`: the What record's account when What is an Account (itself) or
  has an `AccountId` (Opportunity); otherwise the Who contact's account; null
  for a lead. A What account wins over the Who contact's account.
- Event with no times: two `REQUIRED_FIELD_MISSING` errors,
  `[DurationInMinutes]` and `[ActivityDateTime]`. `ActivityDateTime` alone:
  `[DurationInMinutes]` missing. Start plus duration, or start plus end, both
  work and fill the other. Start, end and a mismatched duration:
  `INVALID_FIELD_FOR_INSERT_UPDATE`, "Duration and EndDateTime must match.",
  field `DurationInMinutes`. End before start: `FIELD_INTEGRITY_EXCEPTION`,
  "Event duration cannot be negative", field `EndDateTime`. Over 14 days:
  `FIELD_INTEGRITY_EXCEPTION`, "An event can't last longer than 14 days.",
  field `EndDateTime`. All-day with `ActivityDate`: Start = End = that date
  at 00:00Z, duration 1440, `ActivityDateTime` null.
- `ActivityDate` and `EndDate` follow `StartDateTime`/`EndDateTime` dates.
- Deleting the Who or the What record deletes its activities, even when the
  activity also has the other link.
- SOQL: `Who.Name`, `Who.Type`, `What.Name`, `What.Type`, `Owner.Name`,
  `WHERE What.Type = 'Opportunity'`, `WHERE Who.Name = …`,
  `GROUP BY What.Name` all work. `Account.Tasks` lists only tasks whose
  `WhatId` is the account; `Contact.Tasks` lists tasks whose `WhoId` is the
  contact.
- `Name` describes as a non-queryable object with Id, Name, FirstName,
  LastName, Type, Alias, Email, Phone, Title, Username, IsActive, and more.
- Lead conversion (SOAP `convertLead`): the lead's tasks and events get
  `WhoId` = the new contact, `WhatId` = the new opportunity (left null when
  no opportunity is created), `AccountId` = the new account. The lead's
  notes get `ParentId` = the new contact.
- Changing a Contact's or an Opportunity's `AccountId` moves the
  `AccountId` of the activities linked to it.
- The admin's time zone was America/Los_Angeles. An event starting
  `2027-01-05T02:30Z` got `ActivityDate` 2027-01-04 (the user's local date)
  but `EndDate` 2027-01-05 (the UTC date of the end). All-day events store
  `StartDateTime` at 00:00Z of `ActivityDate` whatever the user's zone; a
  two-day all-day event has duration 2880 and `EndDate` the next day. A task
  created Completed keeps `ActivityDate` null.
- A recurring task (`IsRecurrence` with a recurrence pattern and
  `ActivityDate`) is refused with "You cannot insert or update ActivityDate
  for a recurring task."; recurrence itself is a Salesforce feature we leave
  out.
- Not observed (no restricted session): what `What.Name` returns to a user
  who can't read the What record; activity access for a non-owner.

## Approaches

How `Who.*` and `What.*` find the target's fields:

1. **Prefix-dispatched joins (chosen).** For each target object the caller
   can read, the compiled SQL left-joins that object's table on
   `left(what_id,3) = prefix AND id = what_id` and `COALESCE`s the name
   columns. No new storage; sharing applies per target through the existing
   `parent` clause; custom objects join when they appear. Cost: wider SQL for
   these fields only.
2. **A maintained names table.** Simple, fast reads, but every write, load,
   rename, undelete and empty-bin path must keep it in sync: a new class of
   drift bugs for a Short plan.
3. **A union view over all name columns.** Slows as custom objects grow and
   must be rebuilt on every schema change.

The maintainer picked 1 (2026-12-11), and picked `Who.Name`, `What.Name`,
`What.Type` with `TYPEOF` as a gap over full `TYPEOF` or IDs only.

## Design

### Catalog (`internal/metadata`)

- New `seed_activity.go`: `Task`, `Event`, `Note` with the observed fields,
  labels, picklists, defaults and lengths. Recurrence, reminder and call
  fields store and describe as observed.
- `Task.WhoId` and `Event.WhoId` reference exactly `[Contact, Lead]`.
  `WhatId` references every record object that allows activities: Account,
  Opportunity, Campaign, Product2, Quote, Order if present, and every custom
  object (Salesforce's `enableActivities` default for new custom objects is
  off; ours is on, recorded as a call). Resolved like `polymorphicFields`.
- `Note.ParentId` is polymorphic over all record objects (not setup, not file
  objects), user excluded.
- Polymorphic fields keep their `RelationshipName` when the object/field pair
  is in a new `nameTraversable` set (`Task.Who`, `Task.What`, `Event.Who`,
  `Event.What`, `Note.Parent`). Others (Files) stay as today.
- Child relationships: `Tasks`, `Events` on each `WhatId` target and on
  Contact and Lead (through `WhoId`); `Notes` on each `ParentId` target.
  `NotesAndAttachments` is a gap.
- `Task` and `Event` get `AccountId` (lookup Account, relationship `Account`,
  read-only).
- `TaskStatus`-style closed values: a small built-in table in the catalog
  (`Completed` closed). Admin-defined task statuses are a gap.

### Storage

One forward-only migration (number at merge time, see CONTRIBUTING):
`tasks`, `events`, `notes` record tables with the usual tenant, audit, owner,
bin and change-tracking columns, their bin twins, and indexes on
`(tenant_id, who_id)`, `(tenant_id, what_id)`, `(tenant_id, account_id)`,
`(tenant_id, parent_id)`. `who_id`/`what_id`/`parent_id` carry no FK
(polymorphic); integrity is in `internal/records`. An upgrade test covers the
migration.

### Writes (`internal/records`)

A Before hook per object, in its own file (`activity.go`, `event_times.go`,
`note.go`), run on insert, update, upsert, composite, bulk and load:

- `WhoId` and `WhatId` type checks with the observed messages and codes;
  lead-plus-what refusal.
- Reference existence and read access on the target, like any lookup.
- `AccountId` derivation from What, then Who, on every write that changes
  either.
- Task: `IsClosed` from Status, `CompletedDateTime` set on the write that
  closes and cleared on reopen; `IsHighPriority` from Priority = High;
  `TaskSubtype` defaults to Task.
- Event: the start/end/duration rules above, all-day normalization,
  `ActivityDate`/`EndDate`/`ActivityDateTime` derivation, the 14-day limit.
- Lead conversion (`lead_convert.go`) moves the lead's tasks and events
  (Who → new contact, What → new opportunity or null, AccountId → new
  account) and notes (Parent → new contact), in the conversion transaction.
- Contact and Opportunity update hooks rewrite `AccountId` on the
  activities whose Who or What is the changed record, when its `AccountId`
  changes. Undelete recomputes `AccountId` for restored activities. This is
  the one sync path, bounded to two triggers and covered by tests.
- Dates: `Event.ActivityDate` is the start's date in the **writing user's**
  time zone (`time_zone_sid_key`); `EndDate` is the end's UTC date, as
  observed. All-day events use 00:00Z of `ActivityDate`; duration a multiple
  of 1440. **Log a Call** sets `ActivityDate` to today in the user's zone.
- `IsRecurrence` = true: refused with `FIELD_INTEGRITY_EXCEPTION`, message
  "Recurring activities aren't supported yet.", field `IsRecurrence` (our
  message, recorded as a gap).
- Load mode (Plan 45) keeps source values for derived fields when given,
  like other derived fields. It also stores recurring series and their
  occurrences as given (no expansion, no refusal), so migrated history
  survives. A task owned by a queue loads under Plan 45's unknown-owner
  mapping, since queues aren't in the catalog.
- Delete cascade: deleting a Who, What or Note parent moves its activities
  and notes to the bin with it (bin_cascade), and undelete brings them back.
  Hard delete and empty-bin follow.

### Access

- Object permissions on Task, Event, Note work like any record object;
  default profiles grant them as they grant Account.
- Record access: the owner, plus anyone who can read the Who or the What (an
  `anyParent` OR over both), for read. Edit and delete: the owner, or edit
  access to the What (or Who if no What). Note: follows its parent, like
  Attachment; private notes (`IsPrivate`) only for their owner and admins.
- `Event.IsPrivate`: only the owner sees it.

### SOQL (`internal/soql`)

- Polymorphic traversal for the `nameTraversable` fields: `Who.X`, `What.X`
  and `Parent.X` where X is in the **Name field set**: `Id`, `Name`, `Type`,
  plus `FirstName`, `LastName`, `Email`, `Phone`, `Title` for Who. `Type` is
  computed from the prefix. Other fields: `INVALID_FIELD`, message as
  Salesforce gives for a field not on `Name`.
- Compiles to one `LEFT JOIN` per readable target with the prefix and id in
  the join condition, the target's sharing clause in the join, and
  `COALESCE` across targets. A target the caller can't read, or a row they
  can't see, yields null. Works in SELECT, WHERE, ORDER BY and GROUP BY.
- One hop only (`What.Owner.Name` is `INVALID_FIELD`, a gap).
- `TYPEOF` stays refused.

### API description

`api/candidate-openapi.yaml` gains the three objects' sObject paths through
the existing generic entries, with `x-source` pointing at this observation.
Traffic validation as usual.

### Web app (`web/src`)

Following `docs/ui-ux.md`:

- `ActivityLists.vue` on Account, Contact, Lead, Opportunity and Campaign
  record pages: **Open Activities** (open tasks, and events ending now or
  later) and **Activity History** (closed tasks, past events), each sorted by
  date, showing Subject, Name (Who), Related To (What), Due/Start, Status or
  Duration, Owner. Rows link to the record page. Queries filter by `WhatId`,
  `WhoId`, or for Account also `AccountId`.
- Buttons **New Task**, **Log a Call** (a Task with Status Completed,
  `TaskSubtype` Call, `ActivityDate` today) and **New Event** open the
  existing record form in a modal with Who or What prefilled from the page.
- Task and Event use the generic record page and list views; their default
  layouts list the fields above with Who/What shown as names.
- Lookups to a polymorphic field use a type picker plus the existing lookup
  search.
- Classic notes appear in `NotesAttachmentsList` (kind `note`, opens the
  note's record page). New strings go through the catalogs.

### Tests

- Unit: hook rules (every observed error), AccountId derivation, event time
  rules, SOQL compile of traversal with and without target access.
- Database: tenant isolation, sharing (a user who can read the What sees the
  task and the name; one who can't sees neither), cascade and undelete,
  upgrade test.
- Black-box acceptance (CI only): JSforce creates, queries with `Who.Name` /
  `What.Type`, updates and deletes tasks, events and notes and hits each
  observed error; a Playwright suite logs a call and creates an event from an
  Account page and sees them in the lists.

### Documentation

`docs/compat/plan-40-activities-notes.md` (observations, gaps), compat page
rows, roadmap implementation record, `docs/paths` status, and the Plan 45
note handoff (classic `Note` now loads).

## Settled after the builder check

- Lead conversion moving activities and notes: observed, now in scope.
- `AccountId` following account changes: observed, two update hooks.
- Time zones: observed, writing user's zone for `ActivityDate`.
- Recurrence and queue owners in load mode: stored / mapped, as above.

## Constraints

- No file over 500 lines; signed-off commits; migration number at merge.
- Timing rules: no wall-clock limits in tests.
- Clean room: wire observation only.

## Left to the builder

- The exact SQL shape of the traversal joins, as long as sharing applies per
  target and existing lookups compile unchanged.
- Layout field order and column widths.
- Where the Open Activities queries split between Task and Event.

## Calls made in this design

- Custom objects allow activities by default (Salesforce: off by default).
- Admin-defined task statuses are a gap; only Completed closes.
- Recurrence is refused, not silently ignored.
- Who/What traversal is limited to the Name field set, one hop.
- What.Name for an unreadable target is null (unobserved in Salesforce).
- Event owner is User only; Task owner User only (queues are a gap; loads
  map queue owners like unknown owners).
- Load mode stores recurring rows as given; ordinary writes refuse them.
- Activities' `AccountId` follows Contact/Opportunity account changes via
  two update hooks (observed), the one sync path in the design.
- Task and Event sharing default is `ControlledByParent`, as
  OpportunityLineItem.
