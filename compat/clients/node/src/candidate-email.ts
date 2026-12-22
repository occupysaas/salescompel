// Plan 52 acceptance: outbound email through the public emailSimple action
// with an unmodified JSforce connection, checked against the records it logs
// and the mail the run's SMTP sink received (D52-01..D52-17).
import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { sharingUser } from "./candidate-sharing.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { emailTemplateFlows } from "./candidate-email-template-steps.ts";
import { emailDeliverabilityFlows } from "./candidate-email-deliverability-steps.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import {
  ACTION,
  assertDescribe,
  invoke,
  refusedInputs,
  result,
  singleEmail,
} from "./candidate-email-support.ts";
import {
  sinkHeader,
  sinkMessages,
  waitForSinkMessages,
  type SinkMessage,
} from "./smtp-sink-messages.ts";

type Row = Record<string, unknown>;

export async function emailFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1] & { sfEnv: NodeJS.ProcessEnv },
) {
  const conn = o.admin;
  const dir = c.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR;
  assert.ok(dir, "the run's SMTP sink directory is set");
  const tag = "p52-" + c.runId;
  const cleanup: LeadFixtures = [];
  const create = async (object: string, fields: Row) => {
    const row = await conn.sobject(object).create(fields);
    assert.ok(row.success && row.id);
    cleanup.push([object, row.id]);
    return row.id;
  };
  const forget = (id: string) => {
    const at = cleanup.findIndex(([, known]) => known === id);
    if (at >= 0) cleanup.splice(at, 1);
  };
  const rows = async (soql: string, scanAll = false) =>
    (await conn.query<Row>(soql, { scanAll })).records.map((record) => {
      const fields: Row = { ...record };
      delete fields.attributes;
      return fields;
    });
  const one = async (soql: string) => {
    const found = await rows(soql);
    assert.equal(found.length, 1, soql);
    return found[0]!;
  };
  const emails = (subject: string) =>
    rows(`SELECT Id FROM EmailMessage WHERE Subject = '${subject}'`);
  const withSubject = (subject: string) => (m: SinkMessage) =>
    sinkHeader(m, "Subject") === subject;
  const delivered = async (subject: string) => {
    const found = await waitForSinkMessages(dir, withSubject(subject));
    assert.equal(found.length, 1, "delivered once: " + subject);
    return found[0]!;
  };
  const sent = async (inputs: Row[], want: ReturnType<typeof result>[]) => {
    const r = await invoke(conn, inputs);
    assert.deepEqual(r.results, want);
    assert.equal(r.status, want.every((w) => w.isSuccess) ? 200 : 400);
  };

  await withReportCleanup(
    async () => {
      await assertDescribe(conn);
      // D52-02: an empty batch, and a body without inputs.
      assert.deepEqual(await invoke(conn, []), { status: 200, results: [] });
      await assert.rejects(conn.requestPost(ACTION, {}), {
        errorCode: "BAD_REQUEST",
        message: "Invalid Request Body",
      });

      const account = await create("Account", { Name: tag });
      const person = tag + "-contact@example.com";
      const contact = await create("Contact", {
        LastName: tag + " contact",
        Email: person,
        AccountId: account,
      });
      const lead = await create("Lead", {
        Company: tag,
        LastName: tag,
        Email: tag + "-lead@example.com",
      });
      const before = await singleEmail(conn);
      // Each address of a successful send counts one (D52-17).
      let counted = 0;

      // D52-08: without logEmailOnSend nothing is recorded; unknown inputs
      // are ignored (D52-06).
      const unlogged = tag + " unlogged";
      await sent(
        [
          {
            emailAddresses: "p52-unlogged@example.com",
            emailSubject: unlogged,
            emailBody: "Not logged.",
            recipientId: contact,
            relatedRecordId: account,
            notAnInput: "ignored",
          },
        ],
        [result()],
      );
      counted += 1;
      assert.deepEqual(await emails(unlogged), []);
      assert.deepEqual(
        await rows(`SELECT Id FROM Task WHERE Subject = 'Email: ${unlogged}'`),
        [],
      );
      assert.deepEqual((await delivered(unlogged)).to, [
        "p52-unlogged@example.com",
      ]);

      // D52-09, D52-10, D52-12: a logged send to a Contact with an Account.
      const subject = tag + " logged";
      const body = "Hello from the acceptance run.\nSecond line.";
      const second = "p52-second@example.com";
      const cc = "p52-cc@example.org";
      const bcc = "p52-bcc@example.org";
      await sent(
        [
          {
            emailAddresses: `${person}, ${second}`,
            ccRecipientAddressList: cc,
            bccRecipientAddressCollection: [bcc],
            emailSubject: subject,
            emailBody: body,
            recipientId: contact,
            relatedRecordId: account,
            logEmailOnSend: true,
          },
        ],
        [result()],
      );
      counted += 4;
      const email = await one(
        `SELECT Id, Status, Incoming, Subject, Name, TextBody, HtmlBody, FromName, FromAddress, ValidatedFromAddress, ToAddress, CcAddress, BccAddress, MessageDate, RelatedToId, ActivityId, MessageIdentifier, ThreadIdentifier, IsBounced, HasAttachment FROM EmailMessage WHERE Subject = '${subject}'`,
      );
      const emailId = email.Id as string;
      cleanup.push(["EmailMessage", emailId]);
      const task = await one(
        `SELECT Id, Subject, Status, TaskSubtype, Priority, WhoId, WhatId, AccountId, ActivityDate, CompletedDateTime, OwnerId, Description FROM Task WHERE Id = '${email.ActivityId}'`,
      );
      const user = await one(
        `SELECT Name, Email FROM User WHERE Id = '${task.OwnerId}'`,
      );
      assert.ok(user.Email);
      assert.match(String(email.MessageIdentifier), /^<[^<>@\s]+@[^<>\s]+>$/);
      assert.ok(email.MessageDate);
      assert.deepEqual(email, {
        Id: emailId,
        Status: "3",
        Incoming: false,
        Subject: subject,
        Name: subject,
        TextBody: body,
        HtmlBody: null,
        FromName: user.Name,
        FromAddress: user.Email,
        ValidatedFromAddress: user.Email,
        ToAddress: `${person}; ${second}`,
        CcAddress: cc,
        BccAddress: bcc,
        MessageDate: email.MessageDate,
        RelatedToId: account,
        ActivityId: task.Id,
        MessageIdentifier: email.MessageIdentifier,
        ThreadIdentifier: email.MessageIdentifier,
        IsBounced: false,
        HasAttachment: false,
      });
      assert.match(String(task.ActivityDate), /^\d{4}-\d{2}-\d{2}$/);
      assert.ok(task.CompletedDateTime);
      assert.deepEqual(task, {
        Id: email.ActivityId,
        Subject: "Email: " + subject,
        Status: "Completed",
        TaskSubtype: "Email",
        Priority: "Normal",
        WhoId: contact,
        WhatId: account,
        AccountId: account,
        ActivityDate: task.ActivityDate,
        CompletedDateTime: task.CompletedDateTime,
        OwnerId: task.OwnerId,
        Description: `To: ${person}; ${second}\nCC: ${cc}\nBCC: ${bcc}\nAttachment: --none--\n\nSubject: ${subject}\nBody:\n${body}`,
      });
      const relations = await rows(
        `SELECT RelationType, RelationAddress, RelationId, RelationObjectType FROM EmailMessageRelation WHERE EmailMessageId = '${emailId}'`,
      );
      const relation = (
        type: string,
        address: unknown,
        id: string | null = null,
      ) => ({
        RelationType: type,
        RelationAddress: address,
        RelationId: id,
        RelationObjectType: id ? "Contact" : null,
      });
      // Query rows carry no order and their keys arrive in any order, so
      // rows are sorted by type and address and compared as objects.
      const key = (r: Row) => `${r.RelationType} ${r.RelationAddress}`;
      const order = (list: Row[]) =>
        [...list].sort((a, b) => key(a).localeCompare(key(b)));
      assert.deepEqual(
        order(relations),
        order([
          relation("FromAddress", user.Email),
          relation("ToAddress", person, contact),
          relation("ToAddress", second),
          relation("CcAddress", cc),
          relation("BccAddress", bcc),
        ]),
      );
      const mail = await delivered(subject);
      assert.equal(mail.from, user.Email);
      assert.deepEqual(mail.to, [person, second, cc, bcc]);
      assert.equal(sinkHeader(mail, "Message-ID"), email.MessageIdentifier);
      assert.equal(sinkHeader(mail, "Cc"), `<${cc}>`);
      assert.equal(sinkHeader(mail, "Bcc"), undefined);
      assert.ok(mail.data.includes("Hello from the acceptance run."));

      // D52-02: a mixed batch sends the inputs that pass. The rich one,
      // logged with no target, is an EmailMessage without a Task (D52-11,
      // D52-14).
      const plain = tag + " mixed plain";
      const rich = tag + " mixed rich";
      await sent(
        [
          {
            emailAddresses: "p52-mixed@example.com",
            emailSubject: plain,
            emailBody: "First of three.",
          },
          { emailAddresses: "p52-mixed@example.com", emailBody: "No subject." },
          {
            emailAddressesArray: ["p52-rich@example.org"],
            emailSubject: rich,
            emailBody: "<p>Rich &amp; bold</p>",
            sendRichBody: true,
            logEmailOnSend: true,
          },
        ],
        [
          result(),
          result([
            "REQUIRED_FIELD_MISSING",
            "Because you didn't specify an Email Template ID, the Subject parameter is required.",
          ]),
          result(),
        ],
      );
      counted += 2;
      await delivered(plain);
      await delivered(rich);
      const richEmail = await one(
        `SELECT Id, ActivityId, TextBody, HtmlBody FROM EmailMessage WHERE Subject = '${rich}'`,
      );
      cleanup.push(["EmailMessage", richEmail.Id as string]);
      assert.deepEqual(richEmail, {
        Id: richEmail.Id,
        ActivityId: null,
        TextBody: "Rich & bold",
        HtmlBody: "<html><p>Rich &amp; bold</p></html>",
      });

      // Each refusal fails its input alone, sends nothing and logs nothing.
      const refused = tag + " refused";
      const cases = refusedInputs(
        {
          emailAddresses: "p52-refused@example.com",
          emailSubject: refused,
          emailBody: "Never sent.",
        },
        { contact, lead, account },
      );
      await sent(
        cases.map(([input]) => input),
        cases.map(([, failure]) => result(failure)),
      );
      assert.deepEqual(await emails(refused), []);
      assert.deepEqual(
        await rows(`SELECT Id FROM Task WHERE Subject = 'Email: ${refused}'`),
        [],
      );

      // D52-17: Remaining dropped by the addresses of the sends that passed.
      const after = await singleEmail(conn);
      assert.equal(after.Max, before.Max);
      // The count starts again at midnight UTC; only then may it be higher.
      if (after.day === before.day)
        assert.equal(before.Remaining - after.Remaining, counted);
      else assert.ok(after.Remaining <= after.Max);

      // D52-16: a REST-created EmailMessage is a draft; a sent one is final.
      const draft = await create("EmailMessage", { Subject: tag + " draft" });
      assert.equal(
        (await one(`SELECT Status FROM EmailMessage WHERE Id = '${draft}'`))
          .Status,
        "5",
      );
      assert.ok(
        (
          await conn
            .sobject("EmailMessage")
            .update({ Id: draft, Subject: tag + " draft edited" })
        ).success,
      );
      await assert.rejects(
        conn.sobject("EmailMessage").update({ Id: emailId, Subject: "x" }),
        {
          errorCode: "INSUFFICIENT_ACCESS_OR_READONLY",
          message: "Can only be updated in the draft state",
        },
      );

      // D52-15: deleting the EmailMessage deletes its Task.
      assert.ok((await conn.sobject("EmailMessage").destroy(emailId)).success);
      forget(emailId);
      assert.deepEqual(
        await rows(`SELECT Id FROM Task WHERE Id = '${task.Id}'`),
        [],
      );
      const binned = await rows(
        `SELECT Id, IsDeleted FROM Task WHERE Id = '${task.Id}'`,
        true,
      );
      assert.deepEqual(binned, [{ Id: task.Id, IsDeleted: true }]);

      // Nothing refused reached the sink, and each delivery arrived once.
      const all = await sinkMessages(dir);
      assert.equal(all.filter(withSubject(refused)).length, 0);
      for (const s of [unlogged, subject, plain, rich])
        assert.equal(all.filter(withSubject(s)).length, 1, s);
      o.passed("jsforce-email", "email");
    },
    () =>
      removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      }),
  );
  await emailTemplateFlows(c, o);
  await emailDeliverabilityFlows(c, o);
}
