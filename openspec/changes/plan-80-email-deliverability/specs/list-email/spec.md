# Spec: list-email

## ADDED Requirements

### Requirement: Send one template to many people

`POST candidate/listEmails` SHALL send one Classic template to 1 to 200 Contacts or Leads.

- **Permission.** The sender SHALL need the Send Email permission and the access level `all`, checked at the request and again for each person.
- **One message each.** Each person SHALL get an own message with one address, merged as the sender, and logged as an `EmailMessage`. No recipient SHALL see another's address.
- **Same request.** The same `requestId` from the same user with the same content SHALL return the same list and SHALL send nothing more. With other content it SHALL be refused.

#### Scenario: three people

- **WHEN** a user sends a template to three Contacts
- **THEN** three messages arrive, each with one recipient and that person's values, and three emails are logged.

#### Scenario: repeated request

- **WHEN** the client repeats the request after a lost answer
- **THEN** it gets the same list ID, and nobody gets a second message.

### Requirement: Send only to people who may be emailed

- A person SHALL be skipped when the sender can't read the record, when there is no usable address the sender can read, when `HasOptedOutOfEmail` is true, or when the address bounced.
- Missing, hidden and foreign records SHALL give the same reason.
- An opt-out or bounce in a field hidden from the sender SHALL be honoured, and the reason SHALL NOT name it.
- Opt-out and bounce SHALL be checked at the request, when the message is prepared and before it is delivered.

#### Scenario: hidden opt-out

- **WHEN** a person opted out and the sender can't read `HasOptedOutOfEmail`
- **THEN** the person is skipped with the reason `not-eligible`.

#### Scenario: opt-out after the request

- **WHEN** a person opts out after the list was created and before delivery
- **THEN** no message is sent to that person.

### Requirement: Keep to a daily limit

- List email SHALL count against `MassEmail`, 5,000 addresses per UTC day unless the operator sets another number, and SHALL NOT count against `SingleEmail`.
- All eligible people SHALL be charged in the transaction that stores the list. A list that doesn't fit SHALL be refused as a whole with `MASS_MAIL_LIMIT_EXCEEDED`.
- A person skipped or failed before being queued SHALL be refunded to the day that was charged.

#### Scenario: two lists at once

- **WHEN** the maximum is 10 and two lists of 6 people are created at the same time
- **THEN** exactly one is stored, the other is refused with `MASS_MAIL_LIMIT_EXCEEDED`, and 6 are counted.

### Requirement: Never send twice

- A failure that certainly happened before acceptance SHALL be retried after 1, 5, 15 and 40 minutes, without sending again to anyone else on the list.
- When it can't be known whether the server accepted the message, the person SHALL end as `unknown` and SHALL NOT be sent to again. That SHALL include a worker that stopped between the handover and storing the result. The handover is the moment the `handed_at` mark is stored, right before the message goes to the mail server.
- A message without a stored `handed_at` mark SHALL be tried again within its five attempts and SHALL NOT end as `unknown`. After the fifth it SHALL be `failed`.
- Preparing a person SHALL be tried up to five times, after 1, 5, 15 and 40 minutes, before the person is `failed`.
- One failing person SHALL NOT stop the others.

#### Scenario: lost reply

- **WHEN** the mail server closes the connection after it received the whole message and before replying
- **THEN** the person is `unknown`, and no second message is sent.

#### Scenario: worker stops before the handover

- **WHEN** a worker stops after taking a message and before `handed_at` is stored, and attempts are left
- **THEN** the message is sent once, later.

#### Scenario: short outage

- **WHEN** preparing a person fails twice and then works
- **THEN** the person gets exactly one message.

#### Scenario: temporary refusal

- **WHEN** the server refuses one of three messages with `451` and accepts it later
- **THEN** each of the three people has exactly one message.

### Requirement: Show the result per person

- A list SHALL be `Running` until nobody is pending or queued, then `Sent`. Each person SHALL have a status (`pending`, `queued`, `sent`, `failed`, `skipped`, `unknown`) and a reason.
- Only the sender and users with View All Data or Modify All Data SHALL see a list. Others SHALL get 404.
- The overview SHALL hold the newest 50 lists. Any list SHALL be readable by its ID.
- The answer SHALL hold no addresses.

#### Scenario: another user

- **WHEN** a standard user asks for a list someone else sent
- **THEN** the answer is 404.
