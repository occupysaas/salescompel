# Outbound messages

## ADDED Requirements

### Requirement: Queue with the save

A workflow rule's immediate or time-dependent action and the action of an
after-save record-triggered flow SHALL queue one delivery per message in the
transaction of the save or of the scheduled run. A delivery SHALL hold the
record's id and no field value. A message that a
rule's immediate actions, or the actions of one time trigger, list twice SHALL be
queued once. A record that is deleted after its rule fired SHALL still queue the
message. Nothing SHALL be queued for a refused or rolled
back record, a data load, a message whose switch is off or one that can't be
sent when the save checks it, and nothing SHALL be sent for a rehearsal tenant.

#### Scenario: One record of a batch is refused

- **WHEN** 200 records are created, an active rule sends a message for each, and one record is refused
- **THEN** 199 deliveries are queued.

### Requirement: Check at deploy

A deploy SHALL refuse a file with a message that can't be read or lacks a name,
a usable endpoint, an API version or a user, or that lists a field twice or one
that the object doesn't have. A message with a field that can't be sent SHALL
deploy with a warning and SHALL NOT run. An incomplete message stored before
this change SHALL NOT stop a deploy that doesn't carry it. A deploy SHALL be
refused when a message in its own file is incomplete once the deploy is done.

#### Scenario: The endpoint is missing

- **WHEN** a deployed file holds a message without an endpoint
- **THEN** the deploy fails and names the message.

#### Scenario: The same deploy deletes a field that the message sends

- **WHEN** a package holds a message and deletes one of its fields
- **THEN** the deploy fails and names the message.

### Requirement: Delivery

A worker SHALL send a SOAP 1.1 envelope with up to 100 notifications of one
message, with the record's data at that moment as the "User to send as" may see
it, and an empty session id. Requests SHALL follow the callout runtime's address
rule, and no redirect. No transaction SHALL be open during the request.

#### Scenario: The record changed after the save

- **WHEN** a record changes again before its message is sent
- **THEN** the notification holds the later values.

#### Scenario: The sender may not read a field

- **WHEN** the "User to send as" has no read access to a selected field
- **THEN** the notification leaves that field out.

### Requirement: Acknowledgment and retry

Only status 200 with an `Ack` of `true` or `1` in the outbound namespace SHALL
count as delivered. Any other outcome SHALL be retried at growing intervals of
at most 2 hours. A delivery SHALL become failed 24 hours after it was queued and SHALL
be deleted 7 days later. A message MAY arrive more than once, with the same
notification id.

#### Scenario: Refused, then accepted

- **WHEN** the endpoint answers `Ack` `false` and at the next attempt `true`
- **THEN** the message arrived twice with one notification id, and no delivery is left.

### Requirement: Messages start held after an upgrade or an import

A message SHALL start with its switch on only when a deploy that isn't an import
creates it. A message stored before this change, or created by `import load`,
SHALL start with the switch off. An import that gives a message another endpoint,
other fields or another user to send as, or that replaces a stored one that
can't be read, SHALL turn its switch off and warn. Any other redeploy SHALL NOT change the
switch.

#### Scenario: Upgrade with an active rule

- **WHEN** an org whose active rule uses a stored message is upgraded and a record meets the rule
- **THEN** nothing is queued until an admin turns the message on.

#### Scenario: An import changes the endpoint

- **WHEN** `import load` brings a message whose switch is on, with another endpoint
- **THEN** the switch is off and the deploy result warns about it.

#### Scenario: An import adds a field

- **WHEN** `import load` brings a message whose switch is on, with one more field
- **THEN** the switch is off and the deploy result warns about it.

### Requirement: Setup

Users with Modify All Data SHALL be able to list the messages and the waiting
and failed deliveries, turn a message on or off, download its WSDL, and retry or
delete a delivery. Others SHALL get `403`. Errors SHALL show a code and an HTTP
status, never a response body, a URL or a field value.

#### Scenario: Retry a failed delivery

- **WHEN** an admin retries a failed delivery
- **THEN** it is due now and has another 24 hours.
