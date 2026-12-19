import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import {
  EMAIL_TEMPLATE_FIXTURE,
  PLAIN_NAMES,
  attachmentPart,
  emailTemplateSteps,
  mergeClassic,
  mergedSubject,
  metaSubject,
  renamePath,
  renamedFixture,
  runNames,
} from "../src/candidate-email-template-support.ts";

// Non-alphanumerics are dropped and the last 12 characters kept.
const names = runNames("run-2026-12-19-p79xab12cd");
const fixture = (path: string) =>
  readFileSync(join(EMAIL_TEMPLATE_FIXTURE, path));

test("run names carry the run's suffix and stay developer names", () => {
  assert.deepEqual(names, {
    P79Public: "P79Public_19p79xab12cd",
    P79Shared: "P79Shared_19p79xab12cd",
    P79Text: "P79Text_19p79xab12cd",
    P79Html: "P79Html_19p79xab12cd",
    P79Hidden: "P79Hidden_19p79xab12cd",
  });
  for (const name of Object.values(names))
    assert.match(name, /^[A-Za-z](?:[A-Za-z0-9]|_(?!_))*[A-Za-z0-9]$/);
});

test("the renamed package lists no plain fixture name", () => {
  const { packageXml } = renamedFixture(names);
  assert.doesNotMatch(packageXml, /<members>P79Public<\/members>/);
  for (const plain of PLAIN_NAMES)
    assert.doesNotMatch(packageXml, new RegExp(`[>/]${plain}[</]`), plain);
  const members = [...packageXml.matchAll(/<members>([^<]*)<\/members>/g)];
  assert.deepEqual(
    members.map((m) => m[1]),
    [
      names.P79Public,
      `${names.P79Public}/${names.P79Html}`,
      `${names.P79Public}/${names.P79Text}`,
      names.P79Shared,
      `${names.P79Shared}/${names.P79Hidden}`,
    ],
  );
  // Only the members change.
  const strip = (xml: string) => xml.replace(/<members>[^<]*<\/members>/g, "");
  assert.equal(
    strip(packageXml),
    strip(fixture("package.xml").toString("utf8")),
  );
});

test("the renamed files keep the fixture's bytes at renamed paths", () => {
  const { files } = renamedFixture(names);
  const p = names.P79Public;
  const s = names.P79Shared;
  const want = [
    `email/${p}-meta.xml`,
    `email/${p}/${names.P79Html}.email`,
    `email/${p}/${names.P79Html}.email-meta.xml`,
    `email/${p}/${names.P79Text}.email`,
    `email/${p}/${names.P79Text}.email-meta.xml`,
    `email/${s}-meta.xml`,
    `email/${s}/${names.P79Hidden}.email`,
    `email/${s}/${names.P79Hidden}.email-meta.xml`,
  ];
  assert.deepEqual(Object.keys(files).sort(), want.sort());
  const text = files[`email/${p}/${names.P79Text}.email`];
  assert.ok(text?.equals(fixture("email/P79Public/P79Text.email")));
  const folder = files[`email/${s}-meta.xml`];
  assert.ok(folder?.equals(fixture("email/P79Shared-meta.xml")));
  const other = "email/Other/Note.email";
  assert.equal(renamePath(names, other), other);
});

test("the expected merge fills fields, defaults and blanks", () => {
  const values = {
    "Contact.FirstName": "Ada",
    "contact.phone": null,
    "Account.Name": "P79 {!Contact.FirstName}",
  };
  assert.equal(
    mergeClassic(
      "Hi {!Contact.FirstName}, {! Contact.Phone , none } at {!Account.Name}; {!Lead.Company}.",
      values,
    ),
    "Hi Ada, none at P79 {!Contact.FirstName}; .",
  );
  assert.equal(
    mergedSubject("P79 {!Account.Name}", { "Account.Name": "a\r\nb\nc" }),
    "P79 a b c",
  );
  const meta = fixture("email/P79Public/P79Text.email-meta.xml");
  assert.equal(
    mergedSubject(metaSubject(meta.toString("utf8")), {
      "Contact.FirstName": "Ada",
      "Account.Name": "P79 x send",
    }),
    "P79 note for Ada about P79 x send",
  );
  const body = fixture("email/P79Public/P79Text.email").toString("utf8");
  assert.match(
    mergeClassic(body, { "Contact.FirstName": "Ada" }),
    /^Phone on file: none$/m,
  );
});

test("the attachment part is found by its file name and decoded", () => {
  const bytes = Buffer.from("P79 attachment bytes\n");
  const data = [
    "From: a@example.com",
    "Subject: x",
    "MIME-Version: 1.0",
    "Content-Type: multipart/mixed; boundary=b0",
    "",
    "--b0",
    "Content-Type: text/plain; charset=utf-8",
    "Content-Transfer-Encoding: quoted-printable",
    "",
    "Body",
    "--b0",
    "Content-Disposition: attachment; filename=p79-note.txt",
    "Content-Transfer-Encoding: base64",
    "Content-Type: text/plain; charset=utf-8",
    "",
    bytes.toString("base64"),
    "--b0--",
    "",
  ].join("\r\n");
  assert.ok(attachmentPart(data, "p79-note.txt")?.equals(bytes));
  assert.equal(attachmentPart(data, "other.txt"), undefined);
  const quoted = data.replace(
    "filename=p79-note.txt",
    'filename="p79 note.txt"',
  );
  assert.ok(attachmentPart(quoted, "p79 note.txt")?.equals(bytes));
});

test("the step names are unique and all in the email-template group", () => {
  assert.equal(new Set(emailTemplateSteps).size, emailTemplateSteps.length);
  assert.equal(emailTemplateSteps.length, 5);
  for (const step of emailTemplateSteps)
    assert.match(step, /^email-template\/[a-z-]+$/);
});
