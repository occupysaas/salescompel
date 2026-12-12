# Activities and notes

## ADDED Requirements

### Requirement: Activity and note records

The catalog SHALL expose Task (00T), Event (00U) and classic Note (002) through describe, REST CRUD, SOQL, composite, bulk and data loads. WhoId SHALL accept Contact or Lead. WhatId SHALL accept activity-enabled targets including Campaign. Classic Note SHALL require Title and a polymorphic ParentId.

#### Scenario: Lead with a related record

- **WHEN** a caller supplies a Lead as WhoId together with any WhatId
- **THEN** the write fails with FIELD_INTEGRITY_EXCEPTION on [WhoId, WhatId] and the message "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)".

### Requirement: Task and event fields

Task SHALL accept an omitted Subject and default Status to Not Started and Priority to Normal. Completed SHALL set IsClosed and CompletedDateTime. Event SHALL derive end or duration from the start and the other supplied value, and reject mismatched, negative or over-14-day durations as recorded in D40-08.

#### Scenario: Unknown task status

- **WHEN** a caller creates a task with an unknown status
- **THEN** the task retains that status and IsClosed is false.

#### Scenario: Calendar dates

- **WHEN** a timed event crosses a date boundary between UTC and the writing user's time zone
- **THEN** ActivityDate uses the local start date and EndDate uses the UTC end date.

#### Scenario: One-day all-day event

- **WHEN** an all-day event is created with ActivityDate alone as its date input
- **THEN** StartDateTime and EndDateTime are midnight UTC on that date, DurationInMinutes is 1440 and ActivityDateTime is null.

### Requirement: Parent lifecycle

Activity AccountId SHALL follow the What account in preference to the Who contact's account, including subsequent changes to a linked Contact or Opportunity. Deleting either linked parent SHALL delete the activity.

#### Scenario: Lead conversion

- **WHEN** a lead with tasks, events and classic notes is converted
- **THEN** its activities reference the new contact, account and opportunity, with WhatId null when conversion creates no opportunity. Its notes move to the contact.

### Requirement: Relationships and access

SOQL SHALL support one-hop Who, What and Parent traversal on supported Name fields in projection, filtering, ordering and grouping. Related values SHALL respect target read access. Activity reads SHALL require object permission and ownership or access to either parent, subject to owner-only private events. Classic notes SHALL follow parent access with private notes restricted to owner and administrators.

#### Scenario: Direct child relationship

- **WHEN** an Account.Tasks subquery selects tasks
- **THEN** it returns tasks linked to the account by WhatId. A derived AccountId alone does not qualify a task.

### Requirement: Record-page activities and notes

Account, Contact, Lead, Opportunity and Campaign pages SHALL present Open Activities and Activity History, and provide New Task, Log a Call and New Event actions with the page record prefilled. Classic notes SHALL appear in Notes & Attachments.

#### Scenario: Log a call

- **WHEN** a user logs a call from a record page
- **THEN** the saved Task has Status Completed, TaskSubtype Call and today's ActivityDate and appears in Activity History for the related record.
