# Spec: activity-email

## ADDED Requirements

### Requirement: Describe the emailSimple action

`GET /services/data/vXX.X/actions/standard` SHALL list the `emailSimple` action, and `GET /services/data/vXX.X/actions/standard/emailSimple` SHALL describe it with the observed label, type, category and 20 inputs, none required and no outputs.

#### Scenario: describing the action

- **WHEN** a client requests the action's description
- **THEN** the response lists the 20 inputs with their types and maximum occurrences, and no outputs.

### Requirement: Send email through the action

`POST …/actions/standard/emailSimple` SHALL send one email per input and answer with one result per input, in order. It SHALL answer 200 when every input succeeds and 400 when any fails, and the successful inputs of a mixed batch SHALL still send. Recipients SHALL come only from the address inputs, and an invalid address, no recipient, a missing subject or a missing body SHALL fail the input with the observed code and message.

#### Scenario: a mixed batch

- **WHEN** a batch holds one valid input and one with an invalid address
- **THEN** the response is 400 with a success result and an error result in input order, and the valid email is sent.

#### Scenario: recipientId alone

- **WHEN** an input has a `recipientId` and no address
- **THEN** it fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR` and "0 recipients".

#### Scenario: no subject

- **WHEN** an input has no subject
- **THEN** it fails with `REQUIRED_FIELD_MISSING` and the Subject message.

### Requirement: Log sent email

With `logEmailOnSend`, the action SHALL create an `EmailMessage` with its `EmailMessageRelation` rows and, when `recipientId` or `relatedRecordId` is given, a completed email Task, all in the transaction that sends the mail. A failed send SHALL leave no record. Without `logEmailOnSend` nothing SHALL be recorded.

#### Scenario: logged send

- **WHEN** an email is sent with `logEmailOnSend` and a `recipientId`
- **THEN** an `EmailMessage` with Status "3", a Task "Email: <subject>" with Status Completed, and one relation per address exist, and the recipient's To row carries the record as `RelationId`.

#### Scenario: failed send

- **WHEN** the transport refuses the message
- **THEN** the input fails and no `EmailMessage`, relation or Task is stored.

#### Scenario: a Lead with a related record

- **WHEN** a logged send names a Lead as `recipientId` and any `relatedRecordId`
- **THEN** it fails with `UNKNOWN_EXCEPTION` and "WhatId is not available with saveAsActivity for sending emails to Leads."

### Requirement: Refuse what is not supported

The action SHALL refuse templates, attachments, sender types other than CurrentUser and threading tokens with SalesCompel wording, SHALL fail an unknown sender type as observed, and SHALL ignore unknown input names.

#### Scenario: a template

- **WHEN** an input names an `emailTemplateId`
- **THEN** it fails with `INVALID_INPUT` and "Email templates aren't supported yet."

### Requirement: Require permission and allowance

Sending SHALL need the Send Email system permission and, when logging, Task create access and read access to the records it logs against. Each address SHALL count one toward a daily per-org `SingleEmail` allowance reported in `/limits`, and a send that would pass the maximum SHALL fail and count nothing. With no transport configured every input SHALL fail.

#### Scenario: allowance used up

- **WHEN** a send would pass the daily maximum
- **THEN** it fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR` and "Probably Limit Exceeded or 0 recipients".

#### Scenario: transport off

- **WHEN** no SMTP URL is configured
- **THEN** every input fails with "Email sending is not turned on for this SalesCompel deployment."

### Requirement: Store email history through the catalog

`EmailMessage` and `EmailMessageRelation` SHALL be in the catalog for describe, SOQL and REST read and delete, and `EmailMessage` SHALL accept REST create with Status defaulting to "5" and updates only while Status is "5". Deleting an `EmailMessage` SHALL delete its Task. Deleting its Task SHALL clear `ActivityId`. Deleting a Contact SHALL keep the email and its Task, with `WhoId` and `RelationId` cleared. Deleting the `RelatedToId` record SHALL delete the `EmailMessage`.

#### Scenario: updating a sent email

- **WHEN** a client updates an `EmailMessage` whose Status is not "5"
- **THEN** the update fails with `INSUFFICIENT_ACCESS_OR_READONLY` and "Can only be updated in the draft state".

#### Scenario: deleting the recipient

- **WHEN** a Contact that received a logged email is deleted
- **THEN** the `EmailMessage` and its Task remain with `WhoId` null and the relation's `RelationId` cleared.

### Requirement: Compose email from a record page

The record page's activity panel SHALL offer an Email action, when email is on and the user may send, that opens a modal dialog with To, Cc, Bcc, Subject and Body, sends through the same code path with logging on, shows errors inside the dialog, and on success closes it and reloads Activity History.

#### Scenario: emailing a contact

- **WHEN** a user sends from a Contact page
- **THEN** To starts with the contact's email, the send uses `recipientId`, and the email appears in Activity History.
