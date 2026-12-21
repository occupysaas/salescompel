# Spec: email-deliverability

## ADDED Requirements

### Requirement: Enforce an access level on every message

Each org SHALL have one email access level: `none`, `system` or `all`.

- **Classes.** `emailSimple`, flow Send Email actions and list email SHALL be user mail and SHALL be sent only at `all`. Flow error emails SHALL be system mail and SHALL be sent at `system` and `all`.
- **One gate.** Every message SHALL pass one gate before it reaches the transport. No other code SHALL call the transport.
- **Queued mail.** Queued mail SHALL be checked when it is queued and again right before each delivery. A message refused at delivery SHALL fail for good and SHALL NOT be sent after the level is raised.
- **Fail closed.** A missing or unknown level, and a message without a class, SHALL be refused.
- **Database errors.** An error while reading the level SHALL NOT count as a refusal; queued mail SHALL be tried again.
- **Order.** Invalid input to `emailSimple` or to a flow's Send Email action SHALL be reported before the level.
- **Refusal.** A refused send SHALL answer `NO_MASS_MAIL_PERMISSION`, SHALL log no email and SHALL NOT use the daily allowance.
- **Tenants.** Existing tenants and new tenants SHALL have the level `all`. Creating the catalog of a tenant that was upgraded without one SHALL keep its settings.
- **Sender.** Flow error emails SHALL keep the From address they have without this change.

#### Scenario: single email at a restricted level

- **WHEN** the level is `system` and a user calls `emailSimple`
- **THEN** the result is `NO_MASS_MAIL_PERMISSION`, no message is sent, no `EmailMessage` is created and the `SingleEmail` limit is unchanged.

#### Scenario: level lowered while mail waits

- **WHEN** a flow queued an email at `all`, the level is lowered to `system`, a delivery is attempted and refused at that level, and the level is later raised to `all`
- **THEN** the email is never sent and the flow's run log names the reason.

#### Scenario: upgrade

- **WHEN** a tenant from an earlier version is upgraded
- **THEN** it sends the same mail as before and its settings equal those of a new tenant, except for the random key.

### Requirement: Set the access level

- `GET` and `PUT candidate/emailDeliverability` SHALL read and set the level and SHALL need Modify All Data. `PUT` SHALL refuse unknown values and fields and SHALL then change nothing.
- `SALESCOMPEL_EMAIL_ACCESS` with `org set` SHALL set the level. An unset variable SHALL leave it unchanged.
- The app SHALL offer Send Email only at `all`.

#### Scenario: standard user

- **WHEN** a user without Modify All Data reads or changes the setting
- **THEN** the answer is 403 and nothing changes.

### Requirement: Store opt-out and bounce fields on people

Contact and Lead SHALL have `HasOptedOutOfEmail` (boolean, false by default), `EmailBouncedDate` (datetime) and `EmailBouncedReason` (text, at most 255 characters).

- `HasOptedOutOfEmail` SHALL be settable on create and update by whoever can create or edit the record. It has no field-level security.
- The two bounce fields SHALL be settable on create and update for Contact, and on update only for Lead.

#### Scenario: create a Lead with a bounce date

- **WHEN** an API client creates a Lead with `EmailBouncedDate`
- **THEN** the create is refused and no Lead is stored.

### Requirement: Track bounces with one-time return addresses

- **Tracked mail.** A message with exactly one recipient that belongs to a logged email, or to a Contact or Lead with that address, SHALL be sent from a return address holding a random token of 128 bits. Other mail SHALL keep its envelope sender.
- **Meaning.** A token SHALL belong to one tenant and one recipient. Only its hash SHALL be stored. It SHALL NOT be logged or queued.
- **Per server.** The operator's mailbox setting SHALL be the only switch.
- **Off by default.** Without a configured bounce mailbox, no envelope sender SHALL change.
- **Configuration.** Incomplete or invalid bounce settings SHALL stop the server's start with an error that names the variable and never its value.

#### Scenario: several recipients

- **WHEN** a message goes to two addresses
- **THEN** its envelope sender is the one used without bounce tracking.

### Requirement: Process bounces safely

- **Accepted input.** Only a delivery status report that names a failure and is addressed to exactly one valid return address SHALL count. Delays, automatic replies and malformed reports SHALL change no record.
- **Marks.** Every bounce SHALL set `IsBounced` on the logged email. Only a permanent failure that blames the recipient's address or mailbox (`5.1.1`, `5.1.2`, `5.1.3`, `5.1.6`, `5.1.10`, `5.2.1`) SHALL also set `EmailBouncedDate` and `EmailBouncedReason` on the person, and only while the person's Email is the address that was sent to.
- **Once.** A token SHALL take effect once.
- **Tenants.** A report SHALL never change a record of another tenant than the one that sent the message. Unknown keys SHALL NOT cause more than one extra lookup of the tenants' keys per poll.
- **Read-only emails.** API callers SHALL still be unable to change a sent email.
- **Early reports.** A report whose token isn't known yet SHALL be kept and looked at again 10 minutes after it was first seen, before it is deleted.
- **No blocking.** A message that can't be processed SHALL be put aside with growing delays and SHALL NOT keep newer reports from being processed. After a database error the message SHALL be tried again.
- **Mailbox.** Only mail to a tokened return address SHALL be deleted. It SHALL be deleted on every final result, also when it isn't a failure, can't be parsed or changes nothing; a result that changes records SHALL be stored first. Unseen mail SHALL be read oldest first. The number of other messages SHALL be logged as a count only. Size, number, nesting and time SHALL be bounded.

#### Scenario: hard bounce

- **WHEN** a report with `Action: failed` and status `5.1.1` arrives for an email to a Contact
- **THEN** the email's `IsBounced` is true and the Contact holds the date and the reason.

#### Scenario: full mailbox

- **WHEN** the status is `5.2.2`
- **THEN** only `IsBounced` is set.

#### Scenario: failure that blames the sender

- **WHEN** the status is `5.1.8` or `5.7.1`
- **THEN** only `IsBounced` is set and the person can still be emailed.

#### Scenario: report before its token

- **WHEN** a report is polled before the send stored its token, and the token is stored a minute later
- **THEN** the bounce is applied.

#### Scenario: many delay notices before a bounce

- **WHEN** 200 delay notices and then one hard bounce wait in the mailbox
- **THEN** the notices are deleted and the bounce is applied by the next poll at the latest.

#### Scenario: old report after a correction

- **WHEN** the user confirmed the address, which blanked the bounce, and the same report arrives again
- **THEN** the Contact stays unmarked.

#### Scenario: another tenant's key

- **WHEN** a report carries a token of one tenant with the key of another
- **THEN** no record changes in either tenant.

### Requirement: Warn about bounced addresses

- The email dialog SHALL warn when the record's Email bounced and is among the recipients: in To, Cc or Bcc, or added by a chosen template. It SHALL NOT send until the user confirms the address or takes it out.
- Confirming SHALL blank both bounce fields. Changing Email in the app SHALL blank them too. Changing Email through the API SHALL NOT.
- The reason SHALL be shown as text only.

#### Scenario: a template adds the address

- **WHEN** a template is chosen on a Contact whose Email bounced and the user empties To
- **THEN** the warning stays and the email can't be sent.

#### Scenario: confirm the address

- **WHEN** a user confirms a bounced address in the dialog
- **THEN** both fields are blank and the email can be sent.

### Requirement: Keep an opt-out on lead conversion

Converting a Lead with `HasOptedOutOfEmail` true SHALL set it on a new Contact. An existing Contact SHALL keep its own value.

#### Scenario: opted-out Lead becomes a new Contact

- **WHEN** a user converts an opted-out Lead into a new Contact
- **THEN** the Contact is opted out.
