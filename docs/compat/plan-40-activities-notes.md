# Plan 40 activities and notes compatibility record

## Reference capture, 2026-12-11

The capture used the reference Base Edition trial org as administrator through public v65.0 REST, SOQL and SOAP `convertLead` with the CLI's bundled JSforce. All probe records were deleted. No IDs, org IDs or instance names are published.

No restricted-user session was available. The capture did not establish what `What.Name` returns when the caller cannot read the target or how a non-owner accesses an activity.

## Changelog review

Pending. No release-note review was performed in this capture.

## Decisions

| ID | Basis | Observed behavior |
| --- | --- | --- |
| D40-01 | observed | **Task** fields: `WhoId` (Contact\|Lead, relationship `Who`), `WhatId` (relationship `What`), `Subject` (combobox, 255), `ActivityDate`, `Status` (picklist, required, default `Not Started`; values Not Started, In Progress, Completed, Waiting on someone else, Deferred; **not restricted**), `Priority` (required, default Normal; High, Normal, Low), `IsHighPriority` (ro), `OwnerId` (User\|Group, required), `Description`, `AccountId` (ro), `IsClosed` (ro), `CompletedDateTime` (ro), `CallDurationInSeconds`, `CallType` (Internal, Inbound, Outbound), `CallDisposition`, `CallObject`, `ReminderDateTime`, `IsReminderSet`, recurrence fields, `TaskSubtype` (Task, Email, ListEmail, Cadence, Call, LinkedIn), `WhoCount`, `WhatCount`, `IsArchived`, audit fields. |
| D40-02 | observed | **Event** fields: as Task for Who/What/Subject/Description/AccountId/Owner, plus `Location`, `IsAllDayEvent`, `ActivityDateTime`, `ActivityDate`, `DurationInMinutes`, `StartDateTime`, `EndDateTime`, `EndDate` (ro), `IsPrivate`, `ShowAs` (Busy*, OutOfOffice, Free), `IsChild`, `IsGroupEvent`, `GroupEventType` (ro), `EventSubtype` (Event), reminder and recurrence fields. |
| D40-03 | observed | **Note** fields: `ParentId` (required, polymorphic, relationship `Parent`), `Title` (required), `IsPrivate`, `Body` (textarea), `OwnerId` (User), audit fields. `Account.Notes` and `Account.NotesAndAttachments` list it. |
| D40-04 | observed | Lead in `WhoId` with any `WhatId`: `FIELD_INTEGRITY_EXCEPTION`, "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)", fields `[WhoId, WhatId]`. |
| D40-05 | observed | `WhatId` of a non-target type: `FIELD_INTEGRITY_EXCEPTION`, "Related To ID: id value of incorrect type: &lt;id&gt;", field `WhatId`. `WhoId` likewise: "Name ID: id value of incorrect type: &lt;id&gt;", field `WhoId`. |
| D40-06 | observed | Task with no Subject is accepted. Status `Completed` sets `IsClosed` and `CompletedDateTime` (now); an unknown status is stored, `IsClosed` false. |
| D40-07 | observed | `AccountId`: the What record's account when What is an Account (itself) or has an `AccountId` (Opportunity); otherwise the Who contact's account; null for a lead. A What account wins over the Who contact's account. |
| D40-08 | observed | Event with no times: two `REQUIRED_FIELD_MISSING` errors, `[DurationInMinutes]` and `[ActivityDateTime]`. `ActivityDateTime` alone: `[DurationInMinutes]` missing. Start plus duration, or start plus end, both work and fill the other. Start, end and a mismatched duration: `INVALID_FIELD_FOR_INSERT_UPDATE`, "Duration and EndDateTime must match.", field `DurationInMinutes`. End before start: `FIELD_INTEGRITY_EXCEPTION`, "Event duration cannot be negative", field `EndDateTime`. Over 14 days: `FIELD_INTEGRITY_EXCEPTION`, "An event can't last longer than 14 days.", field `EndDateTime`. All-day with `ActivityDate`: Start = End = that date at 00:00Z, duration 1440, `ActivityDateTime` null. |
| D40-09 | observed | `ActivityDate` and `EndDate` follow `StartDateTime`/`EndDateTime` dates. |
| D40-10 | observed | Deleting the Who or the What record deletes its activities, even when the activity also has the other link. |
| D40-11 | observed | SOQL: `Who.Name`, `Who.Type`, `What.Name`, `What.Type`, `Owner.Name`, `WHERE What.Type = 'Opportunity'`, `WHERE Who.Name = …`, `GROUP BY What.Name` all work. `Account.Tasks` lists only tasks whose `WhatId` is the account; `Contact.Tasks` lists tasks whose `WhoId` is the contact. |
| D40-12 | observed | `Name` describes as a non-queryable object with Id, Name, FirstName, LastName, Type, Alias, Email, Phone, Title, Username, IsActive, and more. |
| D40-13 | observed | Lead conversion (SOAP `convertLead`): the lead's tasks and events get `WhoId` = the new contact, `WhatId` = the new opportunity (left null when no opportunity is created), `AccountId` = the new account. The lead's notes get `ParentId` = the new contact. |
| D40-14 | observed | Changing a Contact's or an Opportunity's `AccountId` moves the `AccountId` of the activities linked to it. |
| D40-15 | observed | The admin's time zone was America/Los_Angeles. An event starting `2027-01-05T02:30Z` got `ActivityDate` 2027-01-04 (the user's local date) but `EndDate` 2027-01-05 (the UTC date of the end). All-day events store `StartDateTime` at 00:00Z of `ActivityDate` whatever the user's zone; a two-day all-day event has duration 2880 and `EndDate` the next day. A task created Completed keeps `ActivityDate` null. |
| D40-16 | observed | A recurring task (`IsRecurrence` with a recurrence pattern and `ActivityDate`) is refused with "You cannot insert or update ActivityDate for a recurring task."; recurrence itself is a Salesforce feature we leave out. |

## Known gaps

| ID | Gap | Plan 40 scope |
| --- | --- | --- |
| G40-01 | Recurrence | Recurrence fields describe and store. Ordinary writes refuse `IsRecurrence` true. Loads preserve recurrence data without expanding occurrences. |
| G40-02 | Invitees/shared activities | No `EventRelation`, `TaskRelation`, `TaskWhoRelation` or `EventWhoRelation`. Who and What counts are each 0 or 1. |
| G40-03 | Reminders | Reminder values are stored. Reminders never fire. |
| G40-04 | `TYPEOF` | The parser accepts the expression and the binder refuses it. |
| G40-05 | `OpenActivities`/`ActivityHistories` subqueries | The UI queries Task and Event directly. |
| G40-06 | ContentNote object | Enhanced notes remain readable through ContentVersion and the app. |
| G40-07 | Archived activities and calendars | `IsArchived` is always false. Calendars, including Calendar event owners, are outside scope. |
| G40-08 | Queue owners | Task ownership supports User. Loads map Group owners using the unknown-owner rule. |
| G40-09 | Admin-defined task statuses | Only Completed closes a task. Unknown status strings can be stored. |
| G40-10 | Multi-hop polymorphic traversal | Traversal supports one hop. `What.Owner.Name` returns `INVALID_FIELD`. |
| G40-11 | `NotesAndAttachments` relationship | Classic notes support the Notes child relationship and appear in the app's Notes & Attachments list. The combined SOQL relationship is outside scope. |

The recurrence refusal `Recurring activities aren't supported yet.` and the following all-day Event messages are ours, not observed:

- Invalid all-day duration: `All-day event duration must be a positive multiple of 1440 minutes.`
- Missing all-day date: `Required fields are missing: [ActivityDate]`

Sending email belongs to Plan 52.
