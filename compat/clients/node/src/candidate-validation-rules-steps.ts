// Plan 62 acceptance: validation rules enforced on the candidate, registered
// as validation-rules/<name> in the oauth group after the metadata steps.
// Decisions: docs/compat/plan-62-validation-rules.md (D62-01, -02, -03, -11,
// -12, -15). Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import { inflateRawSync } from "node:zlib";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  bulkBase,
  bulkHttp,
  csvObjects,
  finished,
  ingest,
  results,
  toCsv,
  type Row,
} from "./candidate-bulk-support.ts";
import {
  deployAndWait,
  destroy,
  list,
  parseXml,
} from "./candidate-metadata-support.ts";
import { deployZip, wrap } from "./metadata-zip.ts";

export const validationRuleSteps = ["validation-rules/enforced"];

export const EXCEPTION = "FIELD_CUSTOM_VALIDATION_EXCEPTION";
export const ROLLED_BACK = "ALL_OR_NONE_OPERATION_ROLLED_BACK";
export const ROLLED_BACK_MESSAGE =
  "Record rolled back because not all records were valid and the request was using AllOrNone header";
/** Rows whose LastName starts with this are the only ones the rules judge. */
export const PREFIX = "P62 Accept";

export interface RuleSpec {
  name: string;
  formula: string;
  field: string | null;
  message: string;
}

/** A field rule with markup in its message (D62-03) and a top-of-page rule. */
export const RULES: RuleSpec[] = [
  {
    name: "Compat_P62_Phone",
    formula: `AND(BEGINS(LastName, "${PREFIX}"), ISBLANK(Phone))`,
    field: "Phone",
    message: 'Phone is <b>required</b> & "P62"',
  },
  {
    name: "Compat_P62_Title",
    formula: `AND(BEGINS(LastName, "${PREFIX}"), ISBLANK(Title))`,
    field: null,
    message: "Title is required (top).",
  },
];
export const MEMBERS = RULES.map((r) => "Contact." + r.name);

const escapes: Record<string, string> = {
  "&": "&amp;",
  "<": "&lt;",
  ">": "&gt;",
  '"': "&quot;",
};
/** The REST, Collections and Bulk form of a rule message (D62-03). */
export const wireMessage = (text: string) =>
  text.replace(/[&<>"]/g, (ch) => escapes[ch]!);
const xmlText = (text: string) => text.replace(/[&<>]/g, (ch) => escapes[ch]!);

/** XML text with its entities decoded, named and numeric. */
export function xmlDecode(text: string) {
  return text.replace(/&(#x[0-9a-fA-F]+|#[0-9]+|[a-z]+);/g, (whole, e) => {
    if (e[0] === "#")
      return String.fromCodePoint(
        e[1] === "x" ? parseInt(e.slice(2), 16) : Number(e.slice(1)),
      );
    const named: Record<string, string> = {
      amp: "&",
      lt: "<",
      gt: ">",
      quot: '"',
      apos: "'",
    };
    return named[e] ?? whole;
  });
}

/** objects/Contact.object holding only the rules, for ValidationRule members. */
export function rulesObjectXml(rules: RuleSpec[]) {
  const body = rules
    .map(
      (r) =>
        `<validationRules><fullName>${r.name}</fullName><active>true</active>` +
        `<errorConditionFormula>${xmlText(r.formula)}</errorConditionFormula>` +
        (r.field ? `<errorDisplayField>${r.field}</errorDisplayField>` : "") +
        `<errorMessage>${xmlText(r.message)}</errorMessage></validationRules>`,
    )
    .join("");
  return wrap("CustomObject", body);
}

/** Every failing rule, field rules first, then by name (D62-01, D62-02). */
export function expectedErrors(failing: RuleSpec[], key = "errorCode") {
  return [...failing]
    .sort(
      (a, b) =>
        Number(a.field === null) - Number(b.field === null) ||
        (a.name < b.name ? -1 : a.name > b.name ? 1 : 0),
    )
    .map((r) => ({
      message: wireMessage(r.message),
      [key]: EXCEPTION,
      fields: r.field ? [r.field] : [],
    }));
}

/** REST sObject create refused: HTTP 400 and exactly the D62-01 body. */
export function checkRestRefusal(
  r: { status: number; json?: unknown },
  failing: RuleSpec[],
) {
  assert.equal(r.status, 400, "REST create is refused with 400");
  assert.deepEqual(r.json, expectedErrors(failing), "D62-01 body");
}

/** Collections allOrNone: 200, passing rows rolled back, failing rows keep their errors (D62-11). */
export function checkCollectionsAllOrNone(
  r: { status: number; json?: unknown },
  failing: (RuleSpec[] | null)[],
) {
  assert.equal(r.status, 200, "Collections answer 200");
  const rolledBack = {
    statusCode: ROLLED_BACK,
    message: ROLLED_BACK_MESSAGE,
    fields: [],
  };
  assert.deepEqual(
    r.json,
    failing.map((rules) => ({
      success: false,
      errors: rules
        ? expectedErrors(rules, "statusCode").map((e) => ({
            statusCode: e.statusCode,
            message: e.message,
            fields: e.fields,
          }))
        : [rolledBack],
    })),
    "D62-11 rows",
  );
}

/** sf__Error for a row: each error as CODE:message:field --, nothing between (D62-12). */
export function bulkError(failing: RuleSpec[]) {
  return expectedErrors(failing)
    .map((e) =>
      e.fields.length
        ? `${EXCEPTION}:${e.message}:${e.fields.join(",")} --`
        : `${EXCEPTION}:${e.message}:--`,
    )
    .join("");
}

/** A Bulk 2.0 job that completed with the refused rows in failedResults. */
export function checkBulkJob(
  job: Row,
  failedRows: Row[],
  expected: { lastName: string; failing: RuleSpec[] }[],
  processed: number,
) {
  assert.equal(job.state, "JobComplete", "the job completes");
  assert.equal(job.numberRecordsProcessed, processed);
  assert.equal(job.numberRecordsFailed, expected.length);
  assert.deepEqual(
    failedRows.map((row) => [row.sf__Id, row.LastName, row.sf__Error]),
    expected.map((e) => ["", e.lastName, bulkError(e.failing)]),
    "failedResults rows",
  );
}

/** The validation rules in a retrieved object file: full name to decoded children. */
export function retrievedRules(xml: string) {
  const rules: Record<string, Record<string, string>> = {};
  for (const rule of parseXml(xml).children) {
    if (rule.name !== "validationRules") continue;
    const values = Object.fromEntries(
      rule.children.map((c) => [c.name, xmlDecode(c.text)]),
    );
    rules[values.fullName ?? ""] = values;
  }
  return rules;
}

/** One entry of a zip, stored or deflated; undefined when absent. */
export function zipEntry(zip: Buffer, name: string): string | undefined {
  const end = zip.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  assert.ok(end >= 0, "zip end record");
  let at = zip.readUInt32LE(end + 16);
  for (let i = zip.readUInt16LE(end + 10); i > 0; i--) {
    const method = zip.readUInt16LE(at + 10);
    const size = zip.readUInt32LE(at + 20);
    const length = zip.readUInt16LE(at + 28);
    const local = zip.readUInt32LE(at + 42);
    const entry = zip.subarray(at + 46, at + 46 + length).toString();
    if (entry === name) {
      const start =
        local +
        30 +
        zip.readUInt16LE(local + 26) +
        zip.readUInt16LE(local + 28);
      const data = zip.subarray(start, start + size);
      return (method === 8 ? inflateRawSync(data) : data).toString("utf8");
    }
    at += 46 + length + zip.readUInt16LE(at + 30) + zip.readUInt16LE(at + 32);
  }
  return undefined;
}

interface Options {
  admin: Connection;
  passed: Passed;
}

/** validation-rules/enforced: deploy, refuse on every write API, retrieve, remove. */
export async function validationRuleFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const http = bulkHttp(c, token);
  const [phone, title] = RULES as [RuleSpec, RuleSpec];
  const wipe = async () => {
    const rows = await conn.query<Row>(
      `SELECT Id FROM Contact WHERE LastName LIKE '${PREFIX}%'`,
    );
    for (const row of rows.records)
      await conn.sobject("Contact").destroy(row.Id);
    await destroy(conn, { ValidationRule: MEMBERS });
  };
  const count = async () =>
    (
      await conn.query(
        `SELECT Id FROM Contact WHERE LastName LIKE '${PREFIX}%'`,
      )
    ).totalSize;
  const retrieve = async () => {
    const got = await conn.metadata
      .retrieve({
        unpackaged: {
          types: [{ name: "ValidationRule", members: MEMBERS }],
          version: "65.0",
        } as any,
      })
      .complete();
    assert.equal(got.success, true, "retrieve succeeds");
    const file = zipEntry(
      Buffer.from(got.zipFile, "base64"),
      "unpackaged/objects/Contact.object",
    );
    return file === undefined ? {} : retrievedRules(file);
  };

  await wipe(); // leftovers of an earlier interrupted run
  try {
    // Deploy both rules on Contact through the Metadata API.
    const zip = deployZip(
      { ValidationRule: MEMBERS },
      { "objects/Contact.object": rulesObjectXml(RULES) },
    );
    const deployed = await deployAndWait(conn, zip);
    assert.equal(deployed.status, "Succeeded", "rule deploy succeeds");
    const successes = list(deployed.details?.componentSuccesses).map(
      (s) => s.componentType + ":" + s.fullName,
    );
    for (const member of MEMBERS)
      assert.ok(successes.includes("ValidationRule:" + member), member);

    // REST create: both rules fail, field rule first, message escaped.
    const rest = await http("POST", "/services/data/v65.0/sobjects/Contact", {
      LastName: PREFIX + " Rest",
    });
    checkRestRefusal(rest, [title, phone]);

    // Collections allOrNone: the passing row is rolled back, nothing saved.
    const coll = await http("POST", "/services/data/v65.0/composite/sobjects", {
      allOrNone: true,
      records: [
        {
          attributes: { type: "Contact" },
          LastName: PREFIX + " Coll OK",
          Phone: "555-0100",
          Title: "Buyer",
        },
        {
          attributes: { type: "Contact" },
          LastName: PREFIX + " Coll No Phone",
          Title: "Buyer",
        },
      ],
    });
    checkCollectionsAllOrNone(coll, [null, [phone]]);
    assert.equal(await count(), 0, "allOrNone saved nothing");

    // Bulk 2.0: the job completes; refused rows land in failedResults.
    const rows = [
      [PREFIX + " Bulk OK", "555-0104", "Buyer"],
      [PREFIX + " Bulk No Phone", "", "Buyer"],
      [PREFIX + " Bulk Neither", "", ""],
    ];
    const id = await ingest(
      http,
      { object: "Contact", operation: "insert" },
      toCsv(["LastName", "Phone", "Title"], rows),
    );
    const job = await finished(http, id);
    checkBulkJob(
      job,
      await results(http, id, "failedResults"),
      [
        { lastName: rows[1]![0]!, failing: [phone] },
        { lastName: rows[2]![0]!, failing: [phone, title] },
      ],
      3,
    );
    assert.equal(
      csvObjects(
        (await http("GET", `${bulkBase}/ingest/${id}/successfulResults`)).text,
      ).length,
      1,
      "one row stored",
    );
    await http("DELETE", `${bulkBase}/ingest/${id}`);

    // Retrieve returns both rules as deployed, messages unescaped (D62-03, D62-15).
    const back = await retrieve();
    assert.deepEqual(Object.keys(back).sort(), RULES.map((r) => r.name).sort());
    for (const r of RULES) {
      assert.equal(back[r.name]!.errorConditionFormula, r.formula);
      assert.equal(back[r.name]!.errorMessage, r.message);
      assert.equal(back[r.name]!.errorDisplayField, r.field ?? undefined);
      assert.equal(back[r.name]!.active, "true");
      assert.deepEqual(
        Object.keys(back[r.name]!),
        [
          "fullName",
          "active",
          "errorConditionFormula",
          ...(r.field ? ["errorDisplayField"] : []),
          "errorMessage",
        ],
        "D62-15 child order",
      );
    }

    // A destructive deploy removes them; the refused create now saves.
    await destroy(conn, { ValidationRule: MEMBERS });
    assert.deepEqual(await retrieve(), {}, "no rule is retrieved");
    const saved = await http("POST", "/services/data/v65.0/sobjects/Contact", {
      LastName: PREFIX + " After",
    });
    assert.equal(saved.status, 201, "the create saves without the rules");
  } finally {
    await wipe();
  }
  o.passed("enforced", "validation-rules");
}
