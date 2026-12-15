# Plan 52 — Outbound email from activities Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `emailSimple` sends email over a deployment-configured SMTP server
and logs it as `EmailMessage` plus a completed Task, as observed. Record
pages get an Email dialog that uses the same path.

**Architecture:** A new `internal/mail` package holds the transport (SMTP,
disabled, and a test sink). Two catalog objects, `EmailMessage` and
`EmailMessageRelation`, get their own tables, hooks and access clause. The
action runs per input: reserve the daily allowance, then in one records
transaction write the log, send, and commit. A failed send rolls the log
back and refunds the allowance.

**Tech Stack:** Go 1.25 (`net/smtp`, `crypto/tls`, `mime`), PostgreSQL 17
with forced RLS, pgx v5, Vue 3 / TypeScript, JSforce, Playwright. No new
dependency.

**Spec:** [Plan 52 design](../specs/2026-12-14-plan-52-activity-email-design.md).
Issue #59. Observed 2026-12-14 on the reference trial org.

## Global Constraints

- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- Every commit signed off (`git commit -s`).
- Migration number is taken at merge time; use the next free number now
  (`0031`) and recheck at merge.
- No wall-clock limits in tests. The SMTP timeout (30 s) is a deadline
  only a hang reaches; tests never assert on it.
- No local acceptance script or Playwright suite runs; CI only.
- Clean room: behavior comes from the spec's D52 rows. Error codes and
  messages are copied verbatim from them. SalesCompel wording is copied
  verbatim from the spec's "Refusals" and "Access" sections.
- The action describe's input descriptions are our own text, never the
  reference prose.
- Web work follows `docs/ui-ux.md`. Every new string goes in all five
  catalogs in `locales/messages/` (en_US, de, fr, pt_BR, iw).
- Never log SMTP credentials or message bodies.
- Local checks per task: the package's unit tests, `go vet ./...`,
  `gofmt -l .`, for web tasks `npm run typecheck && npm test && npm run build`
  in `web/`, plus `sh scripts/check-file-size.sh` and `sh scripts/check-dco.sh`.
- Local database: container `sc-p52-pg` on port 55452 (memory note
  "local-test-database").

## Review Focus

1. CR or LF in a subject, display name or address (header injection): the
   input fails before anything is sent or logged. Test in Task 1 (builder)
   and Task 6 (`TestEmailSimpleHeaderInjectionRefused`).
2. An SMTP server that is down or refuses the message: the input fails, no
   `EmailMessage` or Task remains, and the allowance is refunded. Test in
   Task 6 (`TestEmailSimpleSendFailureLeavesNothing`).
3. A user with Send Email who can't read the `recipientId` or
   `relatedRecordId` record: refused like a Task create on that record,
   nothing sent. Test in Task 6 (`TestEmailSimpleUnreadableTargetRefused`).
4. Two tenants: tenant B's user can't log against tenant A's IDs, and
   tenant A's allowance use doesn't touch B's. Test in Task 7
   (`TestEmailAllowancePerTenant`) and Task 6 (`TestEmailSimpleOtherTenantID`).
5. Non-ASCII subject and names (Hebrew, accented Latin): encoded headers
   that the sink decodes back to the same text. Test in Task 1
   (`TestMessageEncodesNonASCIIHeaders`).

---

### Task 0: Compatibility record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-52-activity-email.md` (the spec's D52-01…18
  and G52-01…10 rows, layout of `docs/compat/plan-40-activities-notes.md`,
  evidence columns "pending" until Task 12)
- Create: `openspec/changes/plan-52-activity-email/{proposal.md,tasks.md,specs/activity-email/spec.md}`
  (shape of `openspec/changes/plan-62-validation-rules/`)

- [ ] **Step 1:** Write both.
- [ ] **Step 2:** `openspec validate plan-52-activity-email` passes.
- [ ] **Step 3:** Commit `docs: record Plan 52 observations and gaps`.

### Task 1: Mail transport

**Files:**
- Create: `internal/mail/message.go`, `internal/mail/smtp.go`, `internal/mail/config.go`
- Create: `internal/mail/mailtest/sink.go` (in-process SMTP sink, test-only package)
- Test: `internal/mail/message_test.go`, `internal/mail/smtp_test.go`, `internal/mail/config_test.go`

**Interfaces:**
- Produces:
  - `type Message struct { FromName, FromAddress string; To, Cc, Bcc []string; Subject, Text, HTML, MessageID string }`
  - `type Sender interface { Send(ctx context.Context, m Message) error; Enabled() bool }`
  - `var ErrDisabled = errors.New("email sending is not turned on")`
  - `type Disabled struct{}`: `Enabled()` false, `Send` returns `ErrDisabled`.
  - `func (m Message) Validate() error`: refuses CR/LF in any header value
    or address, refuses an address `net/mail.ParseAddress` rejects.
  - `func (m Message) Bytes(now time.Time) ([]byte, error)`: RFC 5322,
    `mime.QEncoding` for non-ASCII header text, `text/plain; charset=utf-8`
    or `multipart/alternative` when `HTML` is set; `Bcc` never in headers.
  - `type SMTP struct{ … }`, `func NewSMTP(rawURL, password, envelopeFrom string) (*SMTP, error)`:
    `smtp://host:port` STARTTLS required (`?tls=none` allows plain, for
    sinks), `smtps://` implicit TLS, user from the URL, password from the
    argument or the URL. `Send` dials with the context and a 30 s deadline.
    The envelope sender is `envelopeFrom` or `m.FromAddress`.
  - `func FromEnv(getenv func(string) string) (Sender, error)`: reads
    `SALESCOMPEL_SMTP_URL`, `SALESCOMPEL_SMTP_PASSWORD`,
    `SALESCOMPEL_SMTP_ENVELOPE_FROM`. Unset URL → `Disabled{}`. A bad URL →
    error that names the variable, never its value.
  - `mailtest.Start(t testing.TB, opts ...Option) *Sink` with
    `(*Sink).URL() string` (`smtp://127.0.0.1:<port>?tls=none`),
    `Messages() []Received` (`Received{From string; To []string; Data []byte}`),
    `WithTLS()` (STARTTLS with a test certificate) and `RejectAll(code int)`.

- [ ] **Step 1: Write failing tests**
  - `TestMessageRefusesHeaderInjection`: `Subject: "a\r\nBcc: x@example.com"` → `Validate` error; same for `FromName` and each address.
  - `TestMessageEncodesNonASCIIHeaders`: subject `"שלום – café"` round-trips through `mime.WordDecoder`.
  - `TestMessageBccNotInHeaders`, `TestMessageMultipartWhenHTML`.
  - `TestSMTPSendsToSink`: envelope recipients are To+Cc+Bcc; `Data` has the subject.
  - `TestSMTPStartTLSRequired`: a sink without STARTTLS and a URL without `?tls=none` → error, nothing delivered.
  - `TestSMTPRejectSurfaces`: `RejectAll(550)` → `Send` error.
  - `TestFromEnvDisabledByDefault`, `TestFromEnvBadURLHidesValue` (error text lacks the URL).
- [ ] **Step 2:** `go test ./internal/mail/...`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/mail/...`; expect PASS.
- [ ] **Step 5:** Commit `feat(mail): SMTP transport, off by default`.

### Task 2: Storage

**Files:**
- Create: `internal/migration/migrations/0031_activity_email.sql`
- Modify: `internal/migration/migrate.go` (entry 31, "activity email")
- Test: `internal/migration/activity_email_test.go`

**Interfaces:**
- Produces:
  - `public.email_messages` (+ bin twin, as `tasks`): `tenant_id, id, activity_id, text_body, html_body, headers, subject varchar(3000), from_name varchar(1000), from_address varchar(1000), validated_from_address varchar(255), to_address, cc_address, bcc_address varchar(4000), incoming, has_attachment, status varchar(40) NOT NULL DEFAULT '5', message_date, reply_to_email_message_id, is_externally_visible, message_identifier, thread_identifier, client_thread_identifier varchar(765), is_client_managed, related_to_id, is_tracked, is_opened, first_opened_date, last_opened_date, is_bounced`, booleans `NOT NULL DEFAULT false`, audit columns as `tasks`, `owner_id` (the creator, for access; not in the catalog). Indexes `(tenant_id, activity_id)`, `(tenant_id, related_to_id)`.
  - `public.email_message_relations` (+ bin twin): `tenant_id, id, email_message_id NOT NULL, relation_id, relation_type varchar(40) NOT NULL, relation_address varchar(4000), relation_object_type varchar(40)`, audit columns. Indexes `(tenant_id, email_message_id)`, `(tenant_id, relation_id)`.
  - `sc_setup.permission_sets.permissions_email_single boolean NOT NULL DEFAULT false`, set true for the profiles named 'System Administrator' and 'Standard User' (as `0015_leads.sql` did for Convert Leads), and its `Profile`/`PermissionSet` catalog fields for existing tenants.
  - `sc_catalog.settings.daily_single_emails integer CHECK(daily_single_emails>0)`.
  - `sc_setup.email_usage(tenant_id, day date, used integer NOT NULL, PRIMARY KEY(tenant_id, day))`, RLS forced, runtime grants as `sc_setup.api_usage`.
  - Catalog rows for `EmailMessage` and `EmailMessageRelation` for existing tenants, generated from Task 3's seed the way `0024_activities.sql` was.

- [ ] **Step 1: Write the failing test** `TestActivityEmailMigration`: tables and bin twins match, RLS forced, grants equal `tasks`' and `api_usage`'s, indexes exist, Standard User has `permissions_email_single`, Read Only doesn't; an upgraded tenant describes both objects.
- [ ] **Step 2:** `go test ./internal/migration -run TestActivityEmailMigration`; expect FAIL.
- [ ] **Step 3:** Write the migration (after Task 3's seed exists, regenerate its catalog rows; Tasks 2 and 3 can land in one commit if that is simpler).
- [ ] **Step 4:** `go test ./internal/migration`; fix tests with expected table counts or schema fingerprints.
- [ ] **Step 5:** Commit `feat(migration): email message storage and Send Email permission`.

### Task 3: Catalog and permission

**Files:**
- Create: `internal/metadata/seed_email.go` (`EmailObjects() []Object`)
- Modify: `internal/metadata/seed.go` (append, `seededGrants`), `internal/metadata/seed_setup.go` (`PermissionsEmailSingle`, label "Send Email"), `internal/policy/permissions.go` and `load.go` (`System.EmailSingle`), `internal/metadeploy/permsets.go` (`"EmailSingle": "permissions_email_single"`), `internal/metadata/seed_sharing.go` and `internal/policy/sharing.go` (both objects `ControlledByParent`, like Task)
- Test: `internal/metadata/seed_email_test.go`, `internal/platform/email_catalog_test.go`

**Interfaces:**
- Produces:
  - Prefixes `02s` (EmailMessage), `0CZ` (EmailMessageRelation).
  - `EmailMessage` fields as the spec's "Catalog" list; `Status` picklist `0`…`5` labelled New, Read, Replied, Sent, Forwarded, Draft; `Name` read-only; `ActivityId` lookup to Task, delete behavior SetNull, no child relationship on Task; `RelatedToId` polymorphic over Account, Campaign, Opportunity, Product2, relationship `RelatedTo`, delete behavior Cascade, child relationship `Emails` on each; `ReplyToEmailMessageId` lookup to EmailMessage.
  - `EmailMessageRelation`: `EmailMessageId` master (Cascade, child relationship `EmailMessageRelations`), `RelationId` polymorphic Contact|Lead|User SetNull, `RelationType` restricted picklist ToAddress, CcAddress, BccAddress, FromAddress, OtherAddress, `RelationAddress`, `RelationObjectType` read-only.
  - `policy.System.EmailSingle bool`.
  - Profile grants: System Administrator and Standard User CRUD on both; Read Only read.

- [ ] **Step 1: Write failing tests:** `TestEmailMessageDescribe` (every field, type, length, nillable, createable/updateable as D52-18 and the spec), `TestEmailMessageRelationDescribe`, `TestEmailSingleSystemPermission` (Standard User true, Read Only false, a permission set can grant it), `TestEmailObjectsSharingFixed`.
- [ ] **Step 2:** `go test ./internal/metadata ./internal/policy ./internal/platform -run 'Email'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run plus `go test ./internal/metadata ./internal/policy ./internal/layout ./internal/listviewseed ./internal/metadeploy`; fix catalog-enumerating tests' expected lists.
- [ ] **Step 5:** Commit `feat(metadata): EmailMessage, EmailMessageRelation and Send Email`.

### Task 4: Access

**Files:**
- Create: `internal/soql/sharing_email.go`
- Modify: `internal/soql/sharing.go` (dispatch next to `activityClause`)
- Test: `internal/platform/email_access_test.go`

**Interfaces:**
- Consumes: `activityClause` (Task 40's) for the linked Task.
- Produces: `func (s *sharer) emailClause(alias string, obj metadata.Object, level Level, depth int) string`
  - `EmailMessage` read: `activity_id` names a Task the caller can read at `level`; or no activity and `owner_id` is the caller. View/Modify All Data bypass as elsewhere.
  - `EmailMessageRelation`: its `EmailMessage` at `level`.

- [ ] **Step 1: Failing tests** with Standard Users A and B, Account OWD Private: `TestEmailMessageFollowsTask` (B can't see A's logged email on A's account until the account is shared), `TestUnloggedEmailOwnerOnly`, `TestEmailRelationFollowsMessage`.
- [ ] **Step 2:** `go test ./internal/platform -run 'EmailMessageFollows|UnloggedEmail|EmailRelation'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run plus `go test ./internal/soql`; expect PASS.
- [ ] **Step 5:** Commit `feat(sharing): email messages follow their task`.

### Task 5: EmailMessage writes and cascades

**Files:**
- Create: `internal/records/email_message.go`
- Modify: `internal/records/hooks.go` (register `EmailMessage`, `EmailMessageRelation`), `internal/records/bin_cascade.go` (both `insideSet`; Contact/Lead cascade keeps email Tasks), `internal/records/activity_sync.go` if the Who cascade lives there
- Test: `internal/platform/email_message_rules_test.go`, `internal/platform/email_cascade_test.go`

**Interfaces:**
- Produces:
  - EmailMessage Before: create → `Status` default "5", `owner_id` = caller (extra), `Name` = `Subject`; update → if stored `status` ≠ "5", `INSUFFICIENT_ACCESS_OR_READONLY` "Can only be updated in the draft state" (D52-16). `Load: LoadKeep`.
  - EmailMessage delete deletes its Task (`activity_id`) into the bin with it (D52-15).
  - `func isEmailTask(ctx context.Context, db database, tenant string, ids []string) (map[string]bool, error)`: Tasks an `EmailMessage.activity_id` names.
  - Contact or Lead delete: email Tasks get `who_id` null instead of the D40-10 cascade; `EmailMessageRelation.relation_id` cleared (catalog SetNull).
  - Lock order: the Task before the EmailMessage in every path that holds both. Contact or Lead delete takes no email locks (its email Tasks keep `WhoId` null). Add the rows to the Plan 40 lock table in the compat record in Task 12.

- [ ] **Step 1: Failing tests:** `TestEmailMessageDraftDefault`, `TestEmailMessageSentNotEditable`, `TestEmailMessageDraftEditable`, `TestEmailMessageNameIsSubject`, `TestDeleteTaskClearsActivityId`, `TestDeleteEmailMessageBinsTask`, `TestDeleteContactKeepsEmailTask` (WhoId null; a plain Task on the same Contact is binned), `TestDeleteRelatedAccountBinsEmail`, `TestUndeleteEmailRestoresTask`, `TestContactDeleteEmailLockOrder` (extend `activity_lock_order_test.go`'s pattern: Contact delete against an EmailMessage delete, no deadlock).
- [ ] **Step 2:** `go test ./internal/platform -run 'EmailMessage|ActivityId|EmailTask|RelatedAccountBinsEmail|EmailRestores|EmailLockOrder'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run plus the Plan 40 cascade and lock-order tests (`go test ./internal/platform -run 'Activit|LockOrder|Delete'`); expect PASS.
- [ ] **Step 5:** Commit `feat(records): email message rules and cascades`.

### Task 6: The `emailSimple` action

**Files:**
- Create: `internal/platform/email_inputs.go` (parse and validate, pure), `internal/platform/email_send.go` (log + send), `internal/platform/http_actions.go` (routes, describe)
- Modify: `internal/platform/http.go` (route `parts[0] == "actions"`; base resource map gains `"actions"`), `internal/platform/oauth_http.go` (`Options.Mailer mail.Sender`, nil means `mail.Disabled{}`)
- Test: `internal/platform/email_inputs_test.go`, `internal/platform/email_simple_test.go`, `internal/platform/email_simple_http_test.go`

**Interfaces:**
- Consumes: `mail.Sender`, `mail.Message`, Task write path (`s.recordTx(p).Create(ctx, "Task", …)`), `reserveEmails`/`refundEmails` (Task 7).
- Produces:
  - `type emailInput struct { To, Cc, Bcc []string; Subject, Body string; Rich, Log bool; RecipientID, RelatedID string }`
  - `func parseEmailInput(raw map[string]json.RawMessage) (emailInput, *actionError)` with `type actionError struct{ StatusCode, Message string }`, checking in this order and with these exact results:
    1. any input of the wrong JSON type → `INVALID_ARGUMENT_TYPE` "Unexpected data type for `<name>`: expected `<boolean|string>`" (D52-06); unknown names ignored.
    2. `senderType` not in CurrentUser, DefaultWorkflowUser, OrgWideEmailAddress → `INVALID_ARGUMENT_TYPE` "Invalid sender type: `<value>`"; DefaultWorkflowUser or OrgWideEmailAddress → `INVALID_ARGUMENT_TYPE` "Only the CurrentUser sender type is supported."
    3. `emailTemplateId` → `INVALID_INPUT` "Email templates aren't supported yet."; `attachmentId`/`attachmentIdCollection` → `INVALID_INPUT` "Email attachments aren't supported yet."; a threading token true → `INVALID_INPUT` "Email threading tokens aren't supported yet."
    4. no subject → `REQUIRED_FIELD_MISSING` "Because you didn't specify an Email Template ID, the Subject parameter is required."; no body → same with "the Body parameter is required."
    5. addresses: comma lists split and trimmed, merged with collections, at most 150 per kind (more → `INVALID_INPUT` "You can send an email to at most 150 addresses in each of To, Cc and Bcc." — ours); none → `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR` "0 recipients"; any invalid → `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR` "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: `<comma-joined invalid ones>`".
  - `func (s *Store) SendEmail(ctx context.Context, p Principal, sender mail.Sender, in emailInput, now time.Time) *actionError`, per input:
    1. `!sender.Enabled()` → `UNKNOWN_EXCEPTION` "Email sending is not turned on for this SalesCompel deployment."
    2. `!p.Perms.System().EmailSingle` → `INSUFFICIENT_ACCESS` "You don't have permission to send email."
    3. reserve `len(To)+len(Cc)+len(Bcc)` (Task 7); refused → `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR` "Probably Limit Exceeded or 0 recipients".
    4. in `s.within`: when `Log` and `RecipientID` is a Lead and `RelatedID` set → `UNKNOWN_EXCEPTION` "WhatId is not available with saveAsActivity for sending emails to Leads."; `RelatedID` missing → `INVALID_CROSS_REFERENCE_KEY` "invalid cross reference id"; `RelatedID` not a Task What target → `UNKNOWN_EXCEPTION` "SaveAsActivity is not allowed with whatId that is not supported as a task whatId."; then create the Task (D52-10) when either ID is set, the `EmailMessage` (D52-09, `MessageIdentifier` = `ThreadIdentifier` = `<` + 32 random hex + `@salescompel>`), and relations (D52-12); then `sender.Send`. Any error rolls back and refunds; a send error → `UNKNOWN_EXCEPTION` "The email could not be sent." (ours).
    5. Not logged: the same order without writes; the Task/What checks don't apply.
  - Rich body: `TextBody` = body with tags stripped and entities decoded (`golang.org/x/net/html` is not a dependency: use `html.UnescapeString` and a tag-stripping loop), `HtmlBody` = `<html>` + body + `</html>`.
  - Routes: `GET actions/standard` → `{"actions":[{"label":"Send Email","name":"emailSimple","type":"EMAILSIMPLE","url":"<apiBase>actions/standard/emailSimple"}]}`; `GET actions/standard/emailSimple` → D52-01 shape with our descriptions; `POST` → D52-02 (body without `inputs` → 400 `[{"errorCode":"BAD_REQUEST","message":"Invalid Request Body"}]`; empty → 200 `[]`; any failed input → 400). Other methods → the existing 405 helper.

- [ ] **Step 1: Write failing tests** (sink from Task 1, `Options.Mailer` = SMTP to the sink):
  - `email_inputs_test.go`: one table row per numbered rule above with the exact code and message, plus `TestParseCommaListWithSpaces`.
  - `email_simple_test.go`: `TestEmailSimpleLoggedContactAccount` (D52-09, D52-10, D52-12 values; sink got the mail; `Description` exact), `TestEmailSimpleNotLoggedLeavesNothing` (D52-08), `TestEmailSimpleLogNoTargets` (D52-11), `TestEmailSimpleLeadWithRelatedRefused`, `TestEmailSimpleContactAsRelatedRefused`, `TestEmailSimpleMissingRelated`, `TestEmailSimpleRichBody` (D52-14), `TestEmailSimpleCcBccRelations`, `TestEmailSimpleDisabled`, `TestEmailSimpleNeedsPermission`, `TestEmailSimpleSendFailureLeavesNothing` (Review Focus 2, `RejectAll(550)`), `TestEmailSimpleUnreadableTargetRefused` (Review Focus 3), `TestEmailSimpleOtherTenantID` (Review Focus 4), `TestEmailSimpleHeaderInjectionRefused` (Review Focus 1).
  - `email_simple_http_test.go`: `TestActionsList`, `TestEmailSimpleDescribe` (20 inputs, names, types, maxOccurs as D52-01, `outputs: []`), `TestEmailSimpleMixedBatch` (400, first succeeds and is delivered, second fails), `TestEmailSimpleEmptyInputs`, `TestEmailSimpleNoInputsKey`, `TestEmailSimpleResultShape` (every key of D52-02).
- [ ] **Step 2:** `go test ./internal/platform -run 'EmailSimple|ParseEmail|ParseComma|ActionsList'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run; expect PASS.
- [ ] **Step 5:** Commit `feat(platform): emailSimple sends and logs email`.

### Task 7: Daily allowance and `/limits`

**Files:**
- Create: `internal/platform/email_usage.go`
- Modify: `internal/platform/http_limits.go` (`SingleEmail` real), `internal/platform/limits_defaults.go` (`SingleEmail` default 5000), `internal/metadata/org.go` (`OrgDefaults.DailySingleEmails`), `cmd/salescompel/admin.go` (`SALESCOMPEL_DAILY_SINGLE_EMAILS`, same rules as `SALESCOMPEL_DAILY_BULK_BATCHES`)
- Test: `internal/platform/email_usage_test.go`, `cmd/salescompel/admin_test.go`

**Interfaces:**
- Produces:
  - `func reserveEmails(ctx context.Context, s *Store, tenant string, n int, now time.Time) (bool, error)`: one statement in its own short transaction, upserting `sc_setup.email_usage` for `now`'s UTC day and adding `n` only when `used + n <= max`; returns whether it was added.
  - `func refundEmails(ctx context.Context, s *Store, tenant string, n int, now time.Time) error`.
  - `func emailUsage(ctx context.Context, s *Store, tenant string, now time.Time) (used, max int64, err error)`.
  - `/limits` `SingleEmail`: `{"Max": max, "Remaining": max-used}`, never below 0 (the candidate never lets `used` pass `max`).

- [ ] **Step 1: Failing tests:** `TestEmailAllowanceStopsAtMax` (max 3: reserve 2 ok, reserve 2 refused, reserve 1 ok), `TestEmailAllowanceRefund`, `TestEmailAllowancePerTenant` (Review Focus 4), `TestLimitsSingleEmail`, `TestAdminDailySingleEmails`.
- [ ] **Step 2:** Run `go test ./internal/platform ./cmd/salescompel -run 'EmailAllowance|LimitsSingleEmail|DailySingleEmails'`; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run, plus `go test ./internal/platform -run Limits`; expect PASS.
- [ ] **Step 5:** Commit `feat(platform): daily single-email allowance`.

### Task 8: Server configuration

**Files:**
- Modify: `cmd/salescompel/serve.go` (build `mail.FromEnv(os.Getenv)`, pass it in `Options.Mailer`; log "email: on (SMTP)" or "email: off" once at start; a bad setting stops start-up with the variable name)
- Create: `internal/platform/http_email_settings.go` (`GET candidate/email/settings` → `{"enabled": bool, "sendEmail": bool}`)
- Test: `cmd/salescompel/serve_test.go`, `internal/platform/email_settings_test.go`

- [ ] **Step 1: Failing tests:** `TestServeEmailOffByDefault`, `TestServeBadSMTPURLFails` (message names `SALESCOMPEL_SMTP_URL`, not the value), `TestEmailSettingsEndpoint` (enabled follows the sender, `sendEmail` follows the permission).
- [ ] **Step 2:** Run; expect FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run; expect PASS.
- [ ] **Step 5:** Commit `feat(serve): configure outbound email`.

### Task 9: API description

**Files:**
- Modify: `api/candidate-openapi.yaml`, `compat/clients/node/test/candidate-openapi-inventory.ts`
- Test: `compat/clients/node/test/candidate-openapi-email.test.ts`

- [ ] **Step 1:** Failing test: the document describes `GET actions/standard`, `GET`/`POST actions/standard/emailSimple`, `GET candidate/email/settings`, and the `EmailMessage` and `EmailMessageRelation` sObject operations, each with `x-source` naming `docs/compat/plan-52-activity-email.md`; the platform's OpenAPI traffic validation covers Task 6's HTTP tests.
- [ ] **Step 2:** `npm test -- candidate-openapi-email` in `compat/clients/node`; expect FAIL.
- [ ] **Step 3:** Add the entries the way Plan 40 added Task's.
- [ ] **Step 4:** Node tests and typecheck, plus `go test ./api ./internal/platform -run OpenAPI`; expect PASS.
- [ ] **Step 5:** Commit `feat(api): describe emailSimple and email objects`.

### Task 10: Web app

**Files:**
- Create: `web/src/records/EmailDialog.vue`, `web/src/records/email-state.ts`
- Modify: `web/src/records/ActivityLists.vue` (Email button when allowed), `locales/messages/*.json`
- Test: `web/test/email-state.test.ts`

**Interfaces:**
- Produces:
  - `loadEmailSettings(): Promise<{ enabled: boolean; sendEmail: boolean }>` (cached per session).
  - `emailDefaults(object: string, record: { Email?: string }): { to: string; recipientId?: string; relatedRecordId?: string }` — Contact/Lead: `to` = record email, `recipientId` = id; others: `to` empty, `relatedRecordId` = id.
  - `sendEmail(form: { to: string; cc: string; bcc: string; subject: string; body: string; recipientId?: string; relatedRecordId?: string }): Promise<void>` posting one input with `logEmailOnSend: true`; throws the first error's message.
- Behavior: button label "Email" beside Task/Call/Event, shown only when `enabled && sendEmail`; dialog per `docs/ui-ux.md` (modal, focus, Escape and closing rules, unsaved-text confirm); errors shown in the dialog; success closes it and reloads the activity lists.

- [ ] **Step 1: Failing tests:** `emailDefaults` for Contact, Lead, Account, Opportunity; `sendEmail` request body exact; error message surfaced; button hidden when disabled.
- [ ] **Step 2:** `npm test -- email-state` in `web/`; expect FAIL.
- [ ] **Step 3:** Implement, with strings in all five catalogs.
- [ ] **Step 4:** `npm test`, `npm run typecheck`, `npm run build`; expect PASS.
- [ ] **Step 5:** Commit `feat(web): send email from record pages`.

### Task 11: Black-box acceptance (runs in CI only)

**Files:**
- Create: `compat/clients/node/src/smtp-sink.ts` (minimal SMTP receiver: EHLO, MAIL, RCPT, DATA, QUIT; writes each message as JSON to a directory), `compat/clients/node/src/candidate-email.ts` (`emailFlows`), `web/test/email.spec.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-service.ts` (start the sink; `recordRuntimeEnvironment` gains `SALESCOMPEL_SMTP_URL=smtp://127.0.0.1:<port>?tls=none` and the sink directory for the browser run), `candidate-acceptance-run.ts`, `candidate-acceptance-contract.ts` (+ its test), `web/playwright.config.ts` (`testMatch` gains `email.spec.ts`)

- [ ] **Step 1:** `emailFlows` with JSforce `requestPost` on the action: describe; logged send on a Contact with an Account; query `EmailMessage`, `EmailMessageRelation`, the Task; unlogged send leaves nothing; mixed batch; each D52 error; delete the `EmailMessage` and find the Task gone; `/limits` `SingleEmail` dropped by the sent count; the sink holds each delivered message. Playwright: from a Contact, Email → fill → Send → the email Task in Activity History and the message in the sink, in English and Hebrew.
- [ ] **Step 2:** Node and web typecheck and unit tests pass (the contract test lists the new flow); do not run the suites locally.
- [ ] **Step 3:** Commit `test(acceptance): outbound email`.

### Task 12: Documentation and handoffs

**Files:**
- Modify: `docs/compat/plan-52-activity-email.md` (evidence links per row, operator guide: the three SMTP variables, the daily allowance variable, the Send Email permission, what "off" looks like), the Plan 40 compat record's lock table (Task before EmailMessage), `docs/paths/README.md` and `docs/paths/plan-52-activity-email.md`, the operator configuration doc that lists `SALESCOMPEL_*` variables, `openspec/changes/plan-52-activity-email/tasks.md`; note in `docs/paths/plan-71-subflows-actions.md` that `mail.Sender` and `Store.SendEmail` are the seams for Flow's Send Email

- [ ] **Step 1:** Update all of them; `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`, `openspec validate plan-52-activity-email`.
- [ ] **Step 2:** Commit `docs: record Plan 52`.
- [ ] **Step 3:** Final whole-branch review, then open the pull request from `plan-52-activity-email` with `Closes #59` (CI runs on the PR).
