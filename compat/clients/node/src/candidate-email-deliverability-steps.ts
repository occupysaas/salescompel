// Plan 80 acceptance: the email access level, bounces and list email with an
// unmodified JSforce connection, the run's SMTP sink and its POP3 bounce
// mailbox (D80-05, D80-08..D80-12, D80-16..D80-22). Registered as
// email-deliverability/<name> and list-email/send in the oauth group, after
// the Plan 79 template steps. Everything runs against the candidate, never
// Salesforce; every name and address is the run's own.
import { provisionLoadTenant } from "./candidate-load-support.ts";
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { sharingUser } from "./candidate-sharing.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployAndWait, destroy } from "./candidate-metadata-support.ts";
import { API, invoke, result } from "./candidate-email-support.ts";
import { deployZip, wrap } from "./metadata-zip.ts";
import {
  sinkHeader,
  sinkMessages,
  waitForSinkMessages,
  type SinkMessage,
} from "./smtp-sink-messages.ts";
import {
  ACCEPTANCE_BOUNCE_ADDRESS,
  dropPop3Message,
  pop3Messages,
} from "./pop3-stub.ts";

export const emailDeliverabilitySteps = [
  "email-deliverability/level",
  "email-deliverability/bounce",
  "list-email/send",
];

/** The candidate polls the mailbox once a minute; only a hang waits this long. */
export const BOUNCE_DEADLINE = 5 * 60_000;
/** List mail is prepared and delivered by the mail worker in the background. */
export const LIST_DEADLINE = 3 * 60_000;

const DELIVERABILITY = API + "/candidate/emailDeliverability";
const LIST_EMAILS = API + "/candidate/listEmails";
const LEVEL_REFUSED: [string, string] = [
  "NO_MASS_MAIL_PERMISSION",
  "This organization's email access level doesn't allow this email.",
];

type Row = Record<string, any>;
type Options = Parameters<typeof sharingUser>[1] & {
  sfEnv: NodeJS.ProcessEnv;
};

export interface ListRecipient {
  id: string;
  status: string;
  reason: string | null;
}
type Count = "total" | "pending" | "queued" | "sent" | "failed" | "skipped";
/** GET candidate/listEmails/{id} (D80-16, D80-20). */
export type ListEmailDetail = Record<Count | "unknown", number> & {
  id: string;
  status: string;
  recipients: ListRecipient[];
};

/**
 * Whether address is a one-time return address below base (D80-08): the base
 * name, "+", a 12-digit organization key and a 26-character token.
 */
export function isReturnAddress(
  address: string,
  base = ACCEPTANCE_BOUNCE_ADDRESS,
): boolean {
  const [local, domain] = base.split("@");
  const quote = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const tag = "[0-9a-f]{12}[a-z2-7]{25}[aeimquy4]";
  const pattern = `^${quote(local!)}\\+${tag}@${quote(domain!)}$`;
  return new RegExp(pattern, "i").test(address);
}

/**
 * A delivery status report (RFC 3462, RFC 3464) to the return address of a
 * message that failed for recipient, with CRLF line ends. Its first and only
 * recipient group says the delivery failed with status.
 */
export function deliveryReport(r: {
  returnPath: string;
  recipient: string;
  id: string;
  status?: string;
  diagnostic?: string;
  date?: Date;
}): string {
  const status = r.status ?? "5.1.1";
  const diagnostic = r.diagnostic ?? `550 ${status} no such user here`;
  const boundary = `p80-report-${r.id}`;
  return [
    "Return-Path: <>",
    `Delivered-To: ${r.returnPath}`,
    `Date: ${(r.date ?? new Date()).toUTCString()}`,
    "From: Mail Delivery System <mailer-daemon@relay.example.com>",
    `To: <${r.returnPath}>`,
    `Subject: Undelivered mail ${r.id}`,
    `Message-ID: <${r.id}@relay.example.com>`,
    "Auto-Submitted: auto-replied",
    "MIME-Version: 1.0",
    "Content-Type: multipart/report; report-type=delivery-status;",
    `\tboundary="${boundary}"`,
    "",
    "This is a delivery status report.",
    "",
    `--${boundary}`,
    "Content-Type: text/plain; charset=us-ascii",
    "",
    `The message for ${r.recipient} could not be delivered.`,
    "",
    `--${boundary}`,
    "Content-Type: message/delivery-status",
    "",
    "Reporting-MTA: dns; relay.example.com",
    "",
    `Final-Recipient: rfc822; ${r.recipient}`,
    "Action: failed",
    `Status: ${status}`,
    `Diagnostic-Code: smtp; ${diagnostic}`,
    "",
    `--${boundary}--`,
    "",
  ].join("\r\n");
}

/**
 * Runs work with the access level set to level, and sets it back to all
 * afterwards, also when setting it or the work failed.
 */
export async function withAccessLevel<T>(
  put: (level: string) => Promise<unknown>,
  level: string,
  work: () => Promise<T>,
): Promise<T> {
  try {
    await put(level);
    return await work();
  } finally {
    await put("all");
  }
}

/** Whether a list email has nobody left pending or queued (D80-20). */
export const settled = (d: ListEmailDetail) => d.pending + d.queued === 0;

/**
 * Checks a settled list email: everyone in sent got the message, optedOut was
 * skipped as opted out, and nothing else happened. IDs are compared by their
 * first 15 characters.
 */
export function checkListEmail(
  d: ListEmailDetail,
  sent: string[],
  optedOut: string,
) {
  const key = (id: string) => id.slice(0, 15);
  assert.equal(d.status, "Sent", "the list is finished");
  // total, pending, queued, sent, failed, skipped, unknown
  const counts = [d.total, d.pending, d.queued, d.sent, d.failed, d.skipped];
  assert.deepEqual(
    [...counts, d.unknown],
    [sent.length + 1, 0, 0, sent.length, 0, 1, 0],
  );
  const order = (list: string[][]) => list.map((r) => r.join(" ")).sort();
  assert.deepEqual(
    order(d.recipients.map((r) => [key(r.id), r.status, r.reason ?? ""])),
    order([
      ...sent.map((id) => [key(id), "sent", ""]),
      [key(optedOut), "skipped", "opted-out"],
    ]),
  );
}

/**
 * Reads until read gives a value. The deadline is one only a hang reaches;
 * nothing here measures speed.
 */
export async function waitFor<T>(
  read: () => Promise<T | undefined>,
  deadlineMs: number,
  what: string,
  pauseMs = 1000,
): Promise<T> {
  const until = Date.now() + deadlineMs;
  for (;;) {
    const value = await read();
    if (value !== undefined) return value;
    if (Date.now() > until) assert.fail("gave up waiting for " + what);
    await new Promise((r) => setTimeout(r, pauseMs));
  }
}

async function rows(conn: Connection, soql: string) {
  return (await conn.query<Row>(soql)).records.map((record) => {
    const fields: Row = { ...record };
    delete fields.attributes;
    return fields;
  });
}

async function one(conn: Connection, soql: string) {
  const found = await rows(conn, soql);
  assert.equal(found.length, 1, soql);
  return found[0]!;
}

const quoted = (values: string[]) => values.map((v) => `'${v}'`).join(", ");

/** The tenant's MassEmail limit (D80-18) and the UTC day it was read on. */
async function massEmail(conn: Connection) {
  const { MassEmail } = await conn.request<{
    MassEmail: { Max: number; Remaining: number };
  }>(API + "/limits");
  return { ...MassEmail, day: new Date().toISOString().slice(0, 10) };
}

export async function emailDeliverabilityFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const dir = c.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR;
  assert.ok(dir, "the run's SMTP sink directory is set");
  const mailbox = c.env.SALESCOMPEL_ACCEPTANCE_POP3_DIR;
  assert.ok(mailbox, "the run's bounce mailbox directory is set");
  const suffix = c.runId.replace(/[^A-Za-z0-9]/g, "").slice(-12);
  const tag = `P80 ${suffix}`;
  const lower = suffix.toLowerCase();
  const folder = `P80List_${suffix}`;
  const template = `P80ListText_${suffix}`;
  const label = `P80 List ${suffix}`;

  // Everything the steps create, removed in the cleanup whatever failed.
  const contacts: string[] = [];
  const subjects: string[] = [];
  let deployed = false;
  const removed = async (object: string, id: string) => {
    assert.ok((await conn.sobject(object).destroy(id)).success, object);
  };
  const contact = async (lastName: string, email: string, more: Row = {}) => {
    const fields = { LastName: lastName, Email: email, ...more };
    const row = await conn.sobject("Contact").create(fields);
    assert.ok(row.success && row.id, "Contact");
    contacts.push(row.id);
    return row.id;
  };
  const withSubject = (subject: string) => (m: SinkMessage) =>
    sinkHeader(m, "Subject") === subject;
  const { conn: isolated } = await provisionLoadTenant(c, "M");
  const setLevel = (level: string) =>
    isolated.requestPut(DELIVERABILITY, { accessLevel: level });
  const levelIs = async (accessLevel: string) =>
    assert.deepEqual(await isolated.request(DELIVERABILITY), {
      accessLevel,
      bounceMailbox: true,
    });
  const bounceOf = (id: string) =>
    one(
      conn,
      `SELECT EmailBouncedDate, EmailBouncedReason FROM Contact WHERE Id = '${id}'`,
    );

  const wipe = async () => {
    const errors: unknown[] = [];
    const attempt = async (step: () => Promise<unknown>) => {
      try {
        await step();
      } catch (error) {
        errors.push(error);
      }
    };
    // Deleting a logged email deletes its Task (D52-15).
    if (subjects.length)
      await attempt(async () => {
        const emails = await rows(
          conn,
          `SELECT Id FROM EmailMessage WHERE Subject IN (${quoted(subjects)})`,
        );
        for (const e of emails) await removed("EmailMessage", e.Id);
      });
    for (const id of contacts) await attempt(() => removed("Contact", id));
    if (deployed) {
      await attempt(() =>
        destroy(conn, { EmailTemplate: [`${folder}/${template}`] }),
      );
      await attempt(() => destroy(conn, { EmailTemplate: [folder] }));
    }
    if (errors.length)
      throw new AggregateError(errors, "email deliverability cleanup failed");
  };

  await withReportCleanup(async () => {
    // email-deliverability/level: at `system`, mail a user writes is refused
    // with NO_MASS_MAIL_PERMISSION and never reaches the sink (D80-05).
    await levelIs("all");
    const refused = `${tag} level`;
    await withAccessLevel(setLevel, "system", async () => {
      await levelIs("system");
      const r = await invoke(isolated, [
        {
          emailAddresses: `p80-${lower}-level@example.com`,
          emailSubject: refused,
          emailBody: "Never sent.",
        },
      ]);
      assert.deepEqual(r, { status: 400, results: [result(LEVEL_REFUSED)] });
    });
    await levelIs("all");
    const leaked = (await sinkMessages(dir)).filter(withSubject(refused));
    assert.equal(leaked.length, 0, "nothing refused reached the sink");
    o.passed("level", "email-deliverability");

    // email-deliverability/bounce: a logged send to one Contact leaves with a
    // one-time return address; a 5.1.1 report to it marks the Contact and
    // the logged email (D80-09..D80-11), and both fields can be blanked.
    const address = `p80-${lower}-bounce@example.com`;
    const person = await contact(`${tag} bounce`, address);
    const subject = `${tag} bounce`;
    subjects.push(subject);
    const sent = await invoke(conn, [
      {
        emailAddresses: address,
        emailSubject: subject,
        emailBody: "This address does not exist.",
        recipientId: person,
        logEmailOnSend: true,
      },
    ]);
    assert.deepEqual(sent, { status: 200, results: [result()] });
    const found = await waitForSinkMessages(dir, withSubject(subject));
    assert.equal(found.length, 1, "delivered once: " + subject);
    const mail = found[0]!;
    assert.deepEqual(mail.to, [address]);
    assert.ok(isReturnAddress(mail.from), "a one-time return address");
    const report = `p80-${lower}-${randomUUID()}`;
    const diagnostic = "550 5.1.1 no such user here";
    dropPop3Message(
      mailbox,
      deliveryReport({
        returnPath: mail.from,
        recipient: address,
        id: report,
        diagnostic,
      }),
    );
    const marked = await waitFor(
      async () => {
        const row = await bounceOf(person);
        return row.EmailBouncedDate ? row : undefined;
      },
      BOUNCE_DEADLINE,
      "the bounce mark",
      2000,
    );
    assert.equal(marked.EmailBouncedReason, diagnostic);
    const logged = await one(
      conn,
      `SELECT Id, IsBounced FROM EmailMessage WHERE Subject = '${subject}'`,
    );
    assert.equal(logged.IsBounced, true, "the logged email is bounced");
    // The report is deleted once applied (D80-13).
    const left = () => pop3Messages(mailbox).some((m) => m.includes(report));
    await waitFor(
      async () => (left() ? undefined : true),
      BOUNCE_DEADLINE,
      "the report's deletion",
    );
    const blanked = await conn.sobject("Contact").update({
      Id: person,
      EmailBouncedDate: null,
      EmailBouncedReason: null,
    });
    assert.ok(blanked.success, "both bounce fields can be blanked");
    assert.deepEqual(await bounceOf(person), {
      EmailBouncedDate: null,
      EmailBouncedReason: null,
    });
    o.passed("bounce", "email-deliverability");

    // list-email/send: one Classic template to three Contacts and one that
    // opted out through simple-salesforce: three messages with one recipient
    // each, the fourth skipped, and MassEmail lower by three (D80-16..D80-22).
    deployed = true;
    const deploy = await deployAndWait(
      conn,
      deployZip(
        { EmailTemplate: [folder, `${folder}/${template}`] },
        {
          [`email/${folder}-meta.xml`]: wrap(
            "EmailFolder",
            `<accessType>Public</accessType><name>${label}</name>`,
          ),
          [`email/${folder}/${template}.email`]:
            "Hello {!Contact.LastName}, this is a list email of the acceptance run.\n",
          [`email/${folder}/${template}.email-meta.xml`]: wrap(
            "EmailTemplate",
            `<available>true</available><encodingKey>UTF-8</encodingKey><name>${label}</name><subject>P80 list note for {!Contact.LastName}</subject><type>text</type><uiType>Aloha</uiType>`,
          ),
        },
      ),
    );
    assert.equal(deploy.success, true, "deploy: " + deploy.errorMessage);
    const { Id: templateId } = await one(
      conn,
      `SELECT Id FROM EmailTemplate WHERE DeveloperName = '${template}'`,
    );
    const people: { id: string; email: string; subject: string }[] = [];
    for (const n of [1, 2, 3]) {
      const lastName = `${tag} list ${n}`;
      const email = `p80-${lower}-list-${n}@example.com`;
      const id = await contact(lastName, email);
      const merged = `P80 list note for ${lastName}`;
      subjects.push(merged);
      people.push({ id, email, subject: merged });
    }
    const optedOutEmail = `p80-${lower}-list-out@example.com`;
    const optedOut = await contact(`${tag} list out`, optedOutEmail, {
      HasOptedOutOfEmail: false,
    });
    const probe = await pythonProbe(c, token, "--person-fields", {
      COMPAT_PROBE_BODY: JSON.stringify({ contactId: optedOut }),
    });
    assert.deepEqual(probe, {
      updated: true,
      optedOut: true,
      hasBouncedDate: true,
      bouncedDate: null,
    });
    const flags = await rows(
      conn,
      `SELECT Id, HasOptedOutOfEmail FROM Contact WHERE Id IN (${quoted([...people.map((p) => p.id), optedOut])})`,
    );
    for (const row of flags)
      assert.equal(row.HasOptedOutOfEmail, row.Id === optedOut, row.Id);

    const before = await massEmail(conn);
    const input = {
      requestId: randomUUID(),
      object: "Contact",
      templateId,
      recipientIds: [...people.map((p) => p.id), optedOut],
    };
    const list = await conn.requestPost<ListEmailDetail>(LIST_EMAILS, input);
    assert.equal(list.total, 4);
    assert.equal(list.pending + list.queued, 3, "three are to be sent");
    assert.equal(list.skipped, 1);
    const skipped = list.recipients.find((r) => r.status === "skipped");
    assert.equal(skipped?.id.slice(0, 15), optedOut.slice(0, 15));
    assert.equal(skipped?.reason, "opted-out");
    // The same request again is the same list, charged once (D80-19).
    const again = await conn.requestPost<ListEmailDetail>(LIST_EMAILS, input);
    assert.equal(again.id, list.id);
    const done = await waitFor(
      async () => {
        const d = await conn.request<ListEmailDetail>(
          `${LIST_EMAILS}/${list.id}`,
        );
        return settled(d) ? d : undefined;
      },
      LIST_DEADLINE,
      "the list email to finish",
      2000,
    );
    checkListEmail(
      done,
      people.map((p) => p.id),
      optedOut,
    );
    const addresses = [...people.map((p) => p.email), optedOutEmail];
    const listed = (m: SinkMessage) => m.to.some((a) => addresses.includes(a));
    const delivered = await waitForSinkMessages(dir, listed, 3, LIST_DEADLINE);
    assert.equal(delivered.length, people.length, "one message per person");
    for (const p of people) {
      const own = delivered.filter((m) => m.to.includes(p.email));
      assert.equal(own.length, 1, p.email);
      assert.deepEqual(own[0]!.to, [p.email], "one recipient each");
      assert.equal(sinkHeader(own[0]!, "Subject"), p.subject);
      assert.ok(isReturnAddress(own[0]!.from), "list mail is tracked");
    }
    const after = await massEmail(conn);
    assert.equal(after.Max, before.Max);
    // The count starts again at midnight UTC; only then may it be higher.
    if (after.day === before.day)
      assert.equal(before.Remaining - after.Remaining, people.length);
    else assert.ok(after.Remaining <= after.Max);
    o.passed("send", "list-email");
  }, wipe);
}
