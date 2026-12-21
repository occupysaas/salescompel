// Plan 79 acceptance: Classic email templates deployed and retrieved with the
// unmodified sf CLI, read by an admin and a standard user, and sent through
// the emailSimple action with JSforce and simple-salesforce, with a file
// attached (D79-01..D79-13). Registered as email-template/<name> in the
// oauth group, after the Plan 52 email journey. Everything runs against the
// candidate, never Salesforce.
import assert from "node:assert/strict";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { sharingUser } from "./candidate-sharing.ts";
import { sfAs } from "./candidate-permissions.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { destroy, emptyProject } from "./candidate-metadata-support.ts";
import { retrievedFile, sameBytes } from "./candidate-flow-steps.ts";
import { invoke, result } from "./candidate-email-support.ts";
import { sinkHeader, waitForSinkMessages } from "./smtp-sink-messages.ts";
import {
  attachmentPart,
  fixtureText,
  mergeClassic,
  mergedSubject,
  metaSubject,
  renamedFixture,
  runNames,
} from "./candidate-email-template-support.ts";

export { emailTemplateSteps } from "./candidate-email-template-support.ts";

type Row = Record<string, any>;
type Options = Parameters<typeof sharingUser>[1] & {
  sfEnv: NodeJS.ProcessEnv;
};
type Values = Record<string, string | null>;
interface Person {
  account: string;
  contact: string;
  email: string;
  phone: string;
  values: Values;
}

const TEXT = "email/P79Public/P79Text.email";
/**
 * A phone per Contact, each with its own exchange: two numbers that share
 * one already match under the standard Contact matching rule, which with
 * the shared first name would refuse the next Contact as a duplicate.
 */
const phone = (n: number) => `${551 + n}-0179`;

const quoted = (ids: string[]) => ids.map((id) => `'${id}'`).join(", ");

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

export async function emailTemplateFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const dir = c.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR;
  assert.ok(dir, "the run's SMTP sink directory is set");
  const names = runNames(c.runId);
  const suffix = names.P79Text.slice("P79Text_".length);
  const tag = `P79 ${suffix}`;
  const passed = (id: string) => o.passed(id, "email-template");
  const fixture = renamedFixture(names);
  const templateBody = fixtureText(TEXT);
  const templateSubject = metaSubject(fixtureText(TEXT + "-meta.xml"));

  // Everything the steps create, removed in the cleanup whatever failed.
  const accounts: string[] = [];
  const contacts: string[] = [];
  const documents: string[] = [];
  let deployed = false;
  let restoreGrant: (() => Promise<void>) | undefined;

  const removed = async (object: string, id: string) => {
    assert.ok((await conn.sobject(object).destroy(id)).success, object);
  };
  const created = async (as: Connection, object: string, fields: Row) => {
    const row = await as.sobject(object).create(fields);
    assert.ok(row.success && row.id, object);
    return row.id;
  };
  let people = 0;
  /** An Account and a Contact with an address the sink receives. */
  const person = async (label: string, as = conn): Promise<Person> => {
    const name = `${tag} ${label}`;
    const own = phone(people++);
    const account = await created(as, "Account", { Name: name });
    accounts.push(account);
    const email = `p79-${suffix.toLowerCase()}-${label}@example.com`;
    const contact = await created(as, "Contact", {
      FirstName: "Ada",
      LastName: name,
      Email: email,
      Phone: own,
      AccountId: account,
    });
    contacts.push(contact);
    const values = {
      "Contact.FirstName": "Ada",
      "Contact.Phone": own,
      "Account.Name": name,
    };
    return { account, contact, email, phone: own, values };
  };
  const delivered = async (subject: string) => {
    const found = await waitForSinkMessages(
      dir,
      (m) => sinkHeader(m, "Subject") === subject,
    );
    assert.equal(found.length, 1, "delivered once: " + subject);
    return found[0]!;
  };
  /** Sends P79Text to p as `as`, logged, and checks what arrived. */
  const sendText = async (
    as: Connection,
    templateId: string,
    p: Person,
    values: Values,
    more: Row = {},
  ) => {
    const r = await invoke(as, [
      {
        emailTemplateId: templateId,
        recipientId: p.contact,
        relatedRecordId: p.account,
        logEmailOnSend: true,
        ...more,
      },
    ]);
    assert.deepEqual(r, { status: 200, results: [result()] });
    const subject = mergedSubject(templateSubject, values);
    const body = mergeClassic(templateBody, values);
    const mail = await delivered(subject);
    assert.deepEqual(mail.to, [p.email], "the recipient is addressed");
    for (const line of body.split("\n").filter(Boolean))
      assert.ok(mail.data.includes(line), "the body holds: " + line);
    const logged = await one(
      conn,
      `SELECT Id, TextBody, HasAttachment FROM EmailMessage WHERE Subject = '${subject}'`,
    );
    assert.equal(logged.TextBody, body, "the logged body is the merged text");
    return { mail, logged, subject };
  };

  const wipe = async () => {
    const errors: unknown[] = [];
    const attempt = async (step: () => Promise<unknown>) => {
      try {
        await step();
      } catch (error) {
        errors.push(error);
      }
    };
    if (restoreGrant) await attempt(restoreGrant);
    if (accounts.length)
      await attempt(async () => {
        // Deleting a logged email deletes its Task (D52-15).
        const emails = await rows(
          conn,
          `SELECT Id FROM EmailMessage WHERE RelatedToId IN (${quoted(accounts)})`,
        );
        for (const e of emails) await removed("EmailMessage", e.Id);
      });
    for (const id of documents)
      await attempt(() => removed("ContentDocument", id));
    for (const id of contacts) await attempt(() => removed("Contact", id));
    for (const id of accounts) await attempt(() => removed("Account", id));
    if (deployed) {
      // Templates first, then their folders (D79-10).
      await attempt(() =>
        destroy(conn, {
          EmailTemplate: [
            `${names.P79Public}/${names.P79Text}`,
            `${names.P79Public}/${names.P79Html}`,
            `${names.P79Shared}/${names.P79Hidden}`,
          ],
        }),
      );
      await attempt(() =>
        destroy(conn, { EmailTemplate: [names.P79Public, names.P79Shared] }),
      );
    }
    if (errors.length)
      throw new AggregateError(errors, "email template cleanup failed");
  };

  await withReportCleanup(async () => {
    // email-template/deploy-retrieve: sf deploys the run's copy of the
    // fixture in metadata format, so no client conversion touches the bytes.
    const env = { ...o.sfEnv, SF_ACCESS_TOKEN: token };
    const alias = "p79-" + c.runId;
    const sf = (args: string[], cwd: string) =>
      sfAs(
        c,
        env,
        args,
        {
          prefix: "Email templates",
          stage: "cli",
          check: args.slice(0, 3).join("-"),
        },
        cwd,
      );
    const target = ["--target-org", alias, "--api-version", "65.0"];
    const login = await sf(
      [
        "org",
        "login",
        "access-token",
        "--instance-url",
        c.url,
        "--alias",
        alias,
        "--no-prompt",
      ],
      c.scratch,
    );
    assert.equal(login.exit, 0, "sf login exits 0");
    const project = emptyProject(c.scratch, "p79-templates");
    const source = join(project, "p79-deploy");
    mkdirSync(source, { recursive: true });
    writeFileSync(join(source, "package.xml"), fixture.packageXml);
    for (const [path, bytes] of Object.entries(fixture.files)) {
      mkdirSync(dirname(join(source, path)), { recursive: true });
      writeFileSync(join(source, path), bytes);
    }
    deployed = true;
    const deploy = await sf(
      [
        "project",
        "deploy",
        "start",
        "--metadata-dir",
        source,
        ...target,
        "--wait",
        "5",
      ],
      project,
    );
    assert.equal(deploy.exit, 0, "deploy exits 0");
    assert.equal(deploy.json.result?.status, "Succeeded", "deploy succeeds");
    const manifest = join(project, "p79-retrieve.xml");
    writeFileSync(manifest, fixture.packageXml);
    const out = join(project, "p79-retrieved");
    mkdirSync(out, { recursive: true });
    const back = await sf(
      [
        "project",
        "retrieve",
        "start",
        "--manifest",
        manifest,
        "--target-metadata-dir",
        out,
        "--unzip",
        ...target,
        "--wait",
        "5",
      ],
      project,
    );
    assert.equal(back.exit, 0, "retrieve exits 0");
    const paths = Object.keys(fixture.files);
    assert.equal(paths.length, 8, "two folders and three templates");
    for (const path of paths)
      sameBytes(retrievedFile(out, path), fixture.files[path]!, path);
    const developerNames = [names.P79Text, names.P79Html, names.P79Hidden];
    const listed = await rows(
      conn,
      `SELECT Id, DeveloperName, Name, FolderName, TemplateType FROM EmailTemplate WHERE DeveloperName IN (${quoted(developerNames)})`,
    );
    const byName = (a: Row, b: Row) =>
      String(a.DeveloperName).localeCompare(String(b.DeveloperName));
    assert.deepEqual(
      listed.map(({ Id: _id, ...rest }) => rest).sort(byName),
      [
        [names.P79Text, "P79 Text", names.P79Public, "text"],
        [names.P79Html, "P79 Html", names.P79Public, "html"],
        [names.P79Hidden, "P79 Hidden", names.P79Shared, "text"],
      ]
        .map(([DeveloperName, Name, FolderName, TemplateType]) => ({
          DeveloperName,
          Name,
          FolderName,
          TemplateType,
        }))
        .sort(byName),
    );
    const textId = String(
      listed.find((r) => r.DeveloperName === names.P79Text)!.Id,
    );
    passed("deploy-retrieve");

    // email-template/visibility: a standard user reads the Public folder's
    // template and not the Hidden folder's (D79-08).
    const std = await sharingUser(c, o, "p79-template");
    assert.deepEqual(
      await rows(
        std.conn,
        `SELECT DeveloperName FROM EmailTemplate WHERE DeveloperName IN (${quoted([names.P79Text, names.P79Hidden])})`,
      ),
      [{ DeveloperName: names.P79Text }],
    );
    passed("visibility");

    // email-template/send: JSforce merges the Contact and its Account;
    // simple-salesforce sends the same template and reads the subject back.
    const reader = await person("send");
    const sent = await sendText(conn, textId, reader, reader.values);
    assert.equal(sent.logged.HasAttachment, false);
    const py = await person("python");
    const probe = await pythonProbe(c, token, "--email-template", {
      COMPAT_PROBE_BODY: JSON.stringify({
        developerName: names.P79Text,
        recipientId: py.contact,
        relatedRecordId: py.account,
      }),
    });
    assert.equal(probe.error, undefined, "the probe raised nothing");
    assert.equal(probe.templateId, textId);
    assert.deepEqual(probe.success, [true]);
    assert.equal(probe.subject, mergedSubject(templateSubject, py.values));
    passed("send");

    // email-template/attachments: an admin-owned file is sent, and linked to
    // the logged email (D79-11, D79-13).
    const files = await person("files");
    const title = `p79-${suffix.toLowerCase()}-note.txt`;
    const bytes = Buffer.from(`Attachment of acceptance run ${suffix}.\n`);
    const version = await created(conn, "ContentVersion", {
      Title: title,
      PathOnClient: title,
      VersionData: bytes.toString("base64"),
    });
    const document = String(
      (
        await one(
          conn,
          `SELECT ContentDocumentId FROM ContentVersion WHERE Id = '${version}'`,
        )
      ).ContentDocumentId,
    );
    documents.push(document);
    const attached = await sendText(conn, textId, files, files.values, {
      attachmentIdCollection: [version],
    });
    const part = attachmentPart(attached.mail.data, title);
    assert.ok(part, "the message has the file's part");
    assert.ok(part.equals(bytes), "the part holds the file's bytes");
    assert.equal(attached.logged.HasAttachment, true);
    assert.deepEqual(
      await rows(
        conn,
        `SELECT ContentDocumentId FROM ContentDocumentLink WHERE LinkedEntityId = '${attached.logged.Id}'`,
      ),
      [{ ContentDocumentId: document }],
    );
    passed("attachments");

    // email-template/fls: with Contact.Phone hidden from the standard user,
    // {!Contact.Phone, none} merges its default (D79-03). The grant is
    // removed and restored as candidate-search.ts does.
    const own = await person("fls", std.conn);
    const user = (await conn.sobject("User").retrieve(std.id)) as Row;
    const sets = await rows(
      conn,
      `SELECT Id FROM PermissionSet WHERE ProfileId = '${user.ProfileId}'`,
    );
    assert.equal(sets.length, 1, "the profile's permission set");
    const grant = await one(
      conn,
      `SELECT Id, ParentId, SobjectType, Field, PermissionsRead, PermissionsEdit FROM FieldPermissions WHERE ParentId = '${sets[0]!.Id}' AND Field = 'Contact.Phone'`,
    );
    await removed("FieldPermissions", String(grant.Id));
    restoreGrant = async () => {
      const { Id: _id, ...data } = grant;
      await created(conn, "FieldPermissions", data);
      restoreGrant = undefined;
    };
    const hidden = { ...own.values, "Contact.Phone": null };
    const blank = await sendText(std.conn, textId, own, hidden);
    assert.ok(blank.mail.data.includes("Phone on file: none"));
    assert.ok(
      !blank.mail.data.includes(own.phone),
      "the hidden phone is not sent",
    );
    await restoreGrant();
    passed("fls");
  }, wipe);
}
