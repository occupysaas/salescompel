// Plan 63 acceptance: roll-up summary fields calculated on the candidate,
// registered as rollup-summary/calculated in the oauth group after the
// validation rules. Record: docs/compat/plan-63-rollup-summary-fields.md.
// Everything runs against the candidate, never Salesforce.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import {
  bulkBase,
  bulkHttp,
  finished,
  ingest,
  sleep,
  toCsv,
  type Row,
} from "./candidate-bulk-support.ts";
import { deployAndWait, destroy, list } from "./candidate-metadata-support.ts";
import { deployZip, wrap } from "./metadata-zip.ts";

export const rollupSteps = ["rollup-summary/calculated"];

export const MASTER = "Compat_P63_Master__c";
export const DETAIL = "Compat_P63_Line__c";
export const PREFIX = "P63 Accept";
/** Generous: only a hang reaches it. */
export const READY_DEADLINE_MS = 30_000;
const api = "/services/data/v65.0";

export interface RollupSpec {
  name: string;
  label: string;
  operation: "count" | "sum" | "min" | "max";
  /** The detail field it summarizes; none for count. */
  field?: string;
  filter?: { field: string; operation: string; value: string };
  /** The describe type of the result. */
  type: string;
}

/** Four roll-ups on the master: count, filtered sum, min of a date, max. */
export const ROLLUPS: RollupSpec[] = [
  {
    name: "Line_Count__c",
    label: "Line count",
    operation: "count",
    type: "double",
  },
  {
    name: "Won_Amount__c",
    label: "Won amount",
    operation: "sum",
    field: "Amount__c",
    filter: { field: "Won__c", operation: "equals", value: "true" },
    type: "currency",
  },
  {
    name: "First_Due__c",
    label: "First due",
    operation: "min",
    field: "Due__c",
    type: "date",
  },
  {
    name: "Top_Amount__c",
    label: "Top amount",
    operation: "max",
    field: "Amount__c",
    type: "currency",
  },
];
export const ROLLUP_MEMBERS = ROLLUPS.map((r) => `${MASTER}.${r.name}`);
export const DETAIL_FIELDS = ["Master__c", "Amount__c", "Due__c", "Won__c"];
export const DETAIL_MEMBERS = DETAIL_FIELDS.map((f) => `${DETAIL}.${f}`);

const el = (tag: string, text: string) => `<${tag}>${text}</${tag}>`;
const field = (name: string, label: string, type: string, rest = "") =>
  `<fields>${el("fullName", name)}${el("label", label)}${el("type", type)}${rest}</fields>`;
const objectBody = (label: string, plural: string, sharing: string) =>
  el("label", label) +
  el("pluralLabel", plural) +
  "<nameField><label>Name</label><type>Text</type></nameField>" +
  el("sharingModel", sharing);

const filterXml = (f: NonNullable<RollupSpec["filter"]>) =>
  "<summaryFilterItems>" +
  el("field", `${DETAIL}.${f.field}`) +
  el("operation", f.operation) +
  el("value", f.value) +
  "</summaryFilterItems>";

/** One Summary field element for a roll-up spec. */
export function rollupFieldXml(r: RollupSpec) {
  const parts = [
    el("summaryForeignKey", `${DETAIL}.Master__c`),
    el("summaryOperation", r.operation),
    r.field ? el("summarizedField", `${DETAIL}.${r.field}`) : "",
    r.filter ? filterXml(r.filter) : "",
  ];
  return field(r.name, r.label, "Summary", parts.join(""));
}

/** objects/MASTER.object: a text-named object holding the roll-ups. */
export function masterObjectXml() {
  return wrap(
    "CustomObject",
    objectBody("Compat P63 Master", "Compat P63 Masters", "ReadWrite") +
      ROLLUPS.map(rollupFieldXml).join(""),
  );
}

/** objects/DETAIL.object: lines under the master, with the summarized fields. */
export function detailObjectXml() {
  return wrap(
    "CustomObject",
    objectBody("Compat P63 Line", "Compat P63 Lines", "ControlledByParent") +
      field(
        "Master__c",
        "Master",
        "MasterDetail",
        el("referenceTo", MASTER) + el("relationshipName", "Lines"),
      ) +
      field(
        "Amount__c",
        "Amount",
        "Currency",
        el("precision", "16") + el("scale", "2"),
      ) +
      field("Due__c", "Due", "Date") +
      field("Won__c", "Won", "Checkbox", el("defaultValue", "false")),
  );
}

type Rollups = {
  rollups?: { name?: string; operation?: string; status?: string }[];
};

/** True once every listed roll-up is ready; a failed one stops the wait. */
export function allReady(json: unknown) {
  const rollups = (json as Rollups | undefined)?.rollups;
  assert.ok(Array.isArray(rollups), "the endpoint lists roll-ups");
  for (const r of rollups)
    assert.notEqual(r.status, "failed", "a roll-up failed: " + r.name);
  return rollups.length > 0 && rollups.every((r) => r.status === "ready");
}

/** The endpoint lists exactly the four roll-ups with their operations. */
export function checkEndpoint(json: unknown) {
  const rollups = (json as Rollups | undefined)?.rollups ?? [];
  const got = rollups.map((r) => `${r.name}:${r.operation}`).sort();
  const want = ROLLUPS.map((r) => `${r.name}:${r.operation}`).sort();
  assert.deepEqual(got, want, "the endpoint lists the deployed roll-ups");
}

export interface Expected {
  count: number;
  wonSum: number;
  firstDue: string;
  topAmount: number;
}

/** The roll-up values of one master row read through SOQL. */
export function checkValues(row: Row, want: Expected) {
  assert.equal(Number(row.Line_Count__c), want.count, "Line_Count__c");
  assert.equal(Number(row.Won_Amount__c), want.wonSum, "Won_Amount__c");
  assert.equal(row.First_Due__c, want.firstDue, "First_Due__c");
  assert.equal(Number(row.Top_Amount__c), want.topAmount, "Top_Amount__c");
}

/** Describe shows each roll-up as calculated and never writable. */
export function checkDescribe(fields: Row[]) {
  for (const r of ROLLUPS) {
    const f = fields.find((x) => x.name === r.name);
    assert.ok(f, "described: " + r.name);
    assert.equal(f.type, r.type, r.name + " type");
    assert.equal(f.calculated, true, r.name + " calculated");
    assert.equal(f.createable, false, r.name + " createable");
    assert.equal(f.updateable, false, r.name + " updateable");
  }
}

/** A Collections answer in which every row saved. */
export function checkSaved(
  r: { status: number; json?: unknown },
  rows: number,
) {
  assert.equal(r.status, 200, "Collections answer 200");
  const json = r.json as { success?: boolean }[];
  assert.ok(Array.isArray(json) && json.length === rows, "one result per row");
  for (const row of json) assert.equal(row.success, true, "the row saved");
}

/** A Bulk 2.0 insert job that saved every row. */
export function checkBulkInsert(job: Row, rows: number) {
  assert.equal(job.state, "JobComplete", "the job completes");
  assert.equal(Number(job.numberRecordsProcessed), rows);
  assert.equal(Number(job.numberRecordsFailed), 0);
}

interface Options {
  admin: Connection;
  passed: Passed;
}

/** rollup-summary/calculated: deploy, write on every API, read, delete, remove. */
export async function rollupFlows(c: GateContext, o: Options) {
  const conn = o.admin;
  const token = conn.accessToken;
  assert.ok(token, "admin access token");
  const http = bulkHttp(c, token);
  const wipe = async () => {
    let ids: string[] = [];
    try {
      const rows = await conn.query<Row>(`SELECT Id FROM ${MASTER}`);
      ids = rows.records.map((r) => r.Id as string);
    } catch {
      // The object is absent: nothing to delete.
    }
    // Deleting a master removes its lines with it.
    for (const id of ids) await conn.sobject(MASTER).destroy(id);
    // Roll-ups first: a detail object with a roll-up over it is kept.
    await destroy(conn, { CustomField: ROLLUP_MEMBERS });
    await destroy(conn, { CustomObject: [DETAIL] });
    await destroy(conn, { CustomObject: [MASTER] });
  };
  const read = async (id: string) => {
    const rows = await conn.query<Row>(
      `SELECT ${ROLLUPS.map((r) => r.name).join(", ")} FROM ${MASTER} WHERE Id = '${id}'`,
    );
    assert.equal(rows.records.length, 1, "the master row is read");
    return rows.records[0]!;
  };
  const line = (name: string, master: string, rest: Row) => ({
    Name: `${PREFIX} ${name}`,
    Master__c: master,
    ...rest,
  });

  await wipe(); // leftovers of an earlier interrupted run
  try {
    // Both objects and the four roll-ups in one deploy.
    const zip = deployZip(
      {
        CustomObject: [MASTER, DETAIL],
        CustomField: [...DETAIL_MEMBERS, ...ROLLUP_MEMBERS],
      },
      {
        [`objects/${MASTER}.object`]: masterObjectXml(),
        [`objects/${DETAIL}.object`]: detailObjectXml(),
      },
    );
    const deployed = await deployAndWait(conn, zip);
    assert.equal(deployed.status, "Succeeded", "roll-up deploy succeeds");
    const successes = list(deployed.details?.componentSuccesses).map(
      (s) => s.componentType + ":" + s.fullName,
    );
    for (const member of ROLLUP_MEMBERS)
      assert.ok(successes.includes("CustomField:" + member), member);

    // Wait until every roll-up is ready on the candidate endpoint.
    const path = `${api}/candidate/sobjects/${MASTER}/rollups`;
    const end = Date.now() + READY_DEADLINE_MS;
    for (;;) {
      const r = await http("GET", path);
      assert.equal(r.status, 200, "the roll-ups endpoint answers");
      if (allReady(r.json)) {
        checkEndpoint(r.json);
        break;
      }
      assert.ok(Date.now() < end, "roll-ups are ready before the deadline");
      await sleep(250);
    }

    // One master, then lines through REST, Collections and Bulk 2.0.
    const created = await http("POST", `${api}/sobjects/${MASTER}`, {
      Name: `${PREFIX} Master`,
    });
    assert.equal(created.status, 201, "the master is created");
    const master = created.json.id as string;
    const rest = await http(
      "POST",
      `${api}/sobjects/${DETAIL}`,
      line("L1", master, {
        Amount__c: 100,
        Due__c: "2026-03-01",
        Won__c: true,
      }),
    );
    assert.equal(rest.status, 201, "REST line is created");
    const coll = await http("POST", `${api}/composite/sobjects`, {
      allOrNone: true,
      records: [
        {
          attributes: { type: DETAIL },
          ...line("L2", master, {
            Amount__c: 250.5,
            Due__c: "2026-01-15",
            Won__c: false,
          }),
        },
        {
          attributes: { type: DETAIL },
          ...line("L3", master, {
            Amount__c: 40,
            Due__c: "2026-05-20",
            Won__c: true,
          }),
        },
      ],
    });
    checkSaved(coll, 2);
    const l2 = (coll.json as { id: string }[])[0]!.id;
    const job = await ingest(
      http,
      { object: DETAIL, operation: "insert" },
      toCsv(
        ["Name", "Master__c", "Amount__c", "Due__c", "Won__c"],
        [[`${PREFIX} L4`, master, "7.25", "2026-02-10", "true"]],
      ),
    );
    checkBulkInsert(await finished(http, job), 1);
    await http("DELETE", `${bulkBase}/ingest/${job}`);

    // SOQL and describe see the calculated values.
    checkValues(await read(master), {
      count: 4,
      wonSum: 147.25,
      firstDue: "2026-01-15",
      topAmount: 250.5,
    });
    checkDescribe((await conn.sobject(MASTER).describe()).fields as Row[]);

    // Deleting a line recalculates its master.
    const removed = await http("DELETE", `${api}/sobjects/${DETAIL}/${l2}`);
    assert.equal(removed.status, 204, "the line is deleted");
    checkValues(await read(master), {
      count: 3,
      wonSum: 147.25,
      firstDue: "2026-02-10",
      topAmount: 100,
    });
  } finally {
    await wipe();
  }
  o.passed("calculated", "rollup-summary");
}
