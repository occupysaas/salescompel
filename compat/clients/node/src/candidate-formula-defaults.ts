// Plan 64 acceptance: default-value formulas and a REGEX validation rule,
// deployed through the Metadata API and read by JSforce and
// simple-salesforce. Decisions:
// docs/compat/plan-64-formula-functions-defaults.md (D64-03, -07, -13, -14,
// -18). Everything runs against the candidate as admin.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { deployAndWait, destroy, list } from "./candidate-metadata-support.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { deployZip, wrap, type Members } from "./metadata-zip.ts";
import { EXCEPTION } from "./candidate-validation-rules-steps.ts";

type Row = Record<string, any>;

export const formulaDefaultSteps = ["formula/default-values"];

/** Accounts whose Name starts with this are the only ones the rule judges. */
export const PREFIX = "P64 Accept";

export interface DefaultFieldSpec {
  name: string;
  label: string;
  /** Type-specific children of the field, already XML. */
  shape: string;
  formula: string;
}

export const NUM = "Compat_P64_Num__c";
export const TEXT = "Compat_P64_Text__c";

/** A constant Number default and a Text default that reads a global (D64-03). */
export const FIELDS: DefaultFieldSpec[] = [
  {
    name: NUM,
    label: "P64 Num",
    shape: "<type>Number</type><precision>18</precision><scale>0</scale>",
    formula: "40 + 2",
  },
  {
    name: TEXT,
    label: "P64 Text",
    shape: "<type>Text</type><length>80</length>",
    formula: '"p64 " & $User.Id',
  },
];

export const RULE = {
  name: "Compat_P64_Regex",
  formula: `AND(BEGINS(Name, "${PREFIX}"), NOT(REGEX(Name, "${PREFIX} [a-z]+")))`,
  field: "Name",
  message: "Name must end in lower-case letters.",
};

export const FIELD_MEMBERS = FIELDS.map((f) => "Account." + f.name);
export const RULE_MEMBERS = ["Account." + RULE.name];
export const MEMBERS: Members = {
  CustomField: FIELD_MEMBERS,
  ValidationRule: RULE_MEMBERS,
};

const escapes: Record<string, string> = {
  "&": "&amp;",
  "<": "&lt;",
  ">": "&gt;",
};
const xmlText = (text: string) => text.replace(/[&<>]/g, (ch) => escapes[ch]!);

/** objects/Account.object holding both defaulted fields and the rule. */
export function defaultsObjectXml() {
  const fields = FIELDS.map(
    (f) =>
      `<fields><fullName>${f.name}</fullName><label>${f.label}</label>` +
      `${f.shape}<defaultValue>${xmlText(f.formula)}</defaultValue></fields>`,
  ).join("");
  const rule =
    `<validationRules><fullName>${RULE.name}</fullName><active>true</active>` +
    `<errorConditionFormula>${xmlText(RULE.formula)}</errorConditionFormula>` +
    `<errorDisplayField>${RULE.field}</errorDisplayField>` +
    `<errorMessage>${xmlText(RULE.message)}</errorMessage></validationRules>`;
  return wrap("CustomObject", fields + rule);
}

export function defaultsZip() {
  return deployZip(MEMBERS, { "objects/Account.object": defaultsObjectXml() });
}

/** The names the flow creates; each one passes the REGEX rule. */
export const NAMES = {
  jsforce: PREFIX + " jsforce",
  nulled: PREFIX + " nulled",
  python: PREFIX + " python",
};
/** A name the REGEX rule refuses. */
export const REFUSED = PREFIX + " 123";

/** Rows by Name: an omitted field gets its default, one sent as null keeps null (D64-14). */
export function expectedRows(text: string) {
  return [
    [NAMES.jsforce, 42, text],
    [NAMES.nulled, null, text],
    [NAMES.python, 42, text],
  ];
}

/** The defaultValues answer: Num 42, Text the "p64 " prefix and the user's id. */
export function checkDefaultValues(body: unknown) {
  const values = (body as { defaultValues?: Row } | null)?.defaultValues;
  assert.ok(values, "defaultValues object");
  assert.equal(values[NUM], 42, "Num default");
  const text = values[TEXT];
  assert.ok(
    typeof text === "string" && text.startsWith("p64 ") && text.length > 4,
    "Text default reads $User.Id",
  );
  return text;
}

/** formula/default-values: deploy, describe, defaultValues, create on two clients, REGEX. */
export async function formulaDefaultFlows(
  c: GateContext,
  o: { passed: Passed; admin: Connection },
) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const accounts = () =>
    conn.query<Row>(
      `SELECT Id, Name, ${NUM}, ${TEXT} FROM Account WHERE Name LIKE '${PREFIX}%' ORDER BY Name`,
    );
  // Rows first, then the rule, then the fields. Every part runs; a member
  // already gone only warns, so an absent one never hides a real failure.
  const wipe = async () => {
    const failures: unknown[] = [];
    const attempt = async (work: () => Promise<unknown>) => {
      try {
        await work();
      } catch (e) {
        failures.push(e);
      }
    };
    await attempt(async () => {
      const rows = await conn.query<Row>(
        `SELECT Id FROM Account WHERE Name LIKE '${PREFIX}%'`,
      );
      for (const row of rows.records)
        await conn.sobject("Account").destroy(row.Id);
    });
    await attempt(() => destroy(conn, { ValidationRule: RULE_MEMBERS }));
    await attempt(() => destroy(conn, { CustomField: FIELD_MEMBERS }));
    if (failures.length)
      throw new AggregateError(failures, "Plan 64 cleanup failed");
  };

  await wipe(); // leftovers of an earlier interrupted run
  // A cleanup failure after a failed proof is reported beside it, not instead.
  await withReportCleanup(async () => {
    const deployed = await deployAndWait(conn, defaultsZip());
    assert.equal(deployed.status, "Succeeded", "default deploy succeeds");
    const successes = list(deployed.details?.componentSuccesses);
    const names = successes.map((s) => s.componentType + ":" + s.fullName);
    for (const member of FIELD_MEMBERS)
      assert.ok(names.includes("CustomField:" + member), member);
    for (const member of RULE_MEMBERS)
      assert.ok(names.includes("ValidationRule:" + member), member);
    for (const s of successes)
      assert.ok(
        !String(s.problem ?? "").includes("not applied"),
        `${s.fullName} is applied: ${s.problem}`,
      );

    // Describe shows each formula and marks the field defaulted (D64-18).
    const describe = await conn.sobject("Account").describe();
    for (const spec of FIELDS) {
      const field = describe.fields.find((f) => f.name === spec.name) as
        Row | undefined;
      assert.ok(field, spec.name);
      assert.equal(field.defaultValueFormula, spec.formula);
      assert.equal(field.defaultedOnCreate, true);
    }

    const text = checkDefaultValues(
      await conn.request<Row>(
        "/services/data/v65.0/candidate/sobjects/Account/defaultValues",
      ),
    );

    // JSforce: one create omits both fields, one sends Num as null.
    const plain = await conn.sobject("Account").create({ Name: NAMES.jsforce });
    assert.ok(plain.success && plain.id);
    const nulled = await conn
      .sobject("Account")
      .create({ Name: NAMES.nulled, [NUM]: null });
    assert.ok(nulled.success && nulled.id);

    // simple-salesforce: a create that omits both fields.
    const created = await pythonProbe(c, token, "--record-create", {
      COMPAT_PROBE_OBJECT: "Account",
      COMPAT_PROBE_BODY: JSON.stringify({ Name: NAMES.python }),
    });
    assert.equal(created.success, true, "simple-salesforce create");

    // The REGEX rule refuses a name the others pass (D64-07).
    await assert.rejects(conn.sobject("Account").create({ Name: REFUSED }), {
      errorCode: EXCEPTION,
    });

    const rows = await accounts();
    assert.deepEqual(
      rows.records.map((r) => [r.Name, r[NUM], r[TEXT]]),
      expectedRows(text),
    );
  }, wipe);
  o.passed("default-values", "formula");
}
