import assert from "node:assert/strict";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import {
  candidateRequest,
  type FixtureEvent,
  type Response,
} from "./candidate-acceptance-fixtures.ts";
import { journal } from "./candidate-composite-acceptance-support.ts";
import { ROOT } from "./versions.ts";

const base = "/services/data/v65.0";
const fixtures = join(ROOT, "compat/fixtures/plan-56");
async function query(c: GateContext, soql: string) {
  const r = await candidateRequest(
    c,
    "admin",
    base + "/query?q=" + encodeURIComponent(soql),
  );
  assert.equal(r.status, 200);
  return r.body!;
}

export async function importTree(
  c: GateContext,
  cli: (args: string[]) => Promise<unknown>,
  alias: string,
  mode: "files" | "plan",
) {
  const j = journal(c, "tree-" + mode);
  const dir = join(c.scratch, "tree-" + mode);
  await mkdir(dir, { mode: 0o700 });
  const entry = mode === "files" ? "accounts.json" : "plan.json";
  for (const file of mode === "files"
    ? [entry]
    : [entry, "plan-accounts.json", "plan-contacts.json"]) {
    const template = await readFile(join(fixtures, file), "utf8");
    await writeFile(
      join(dir, file),
      template.replaceAll("MARKER-", j.marker("")),
      { mode: 0o600 },
    );
  }
  const events: FixtureEvent[] = [];
  for (const i of [1, 2]) {
    events.push(
      await j.intent("Account", "account" + i),
      await j.intent("Contact", "contact" + i),
    );
  }
  let cliFailed = false;
  try {
    await cli([
      "data",
      "import",
      "tree",
      "--" + mode,
      join(dir, entry),
      "--target-org",
      alias,
      "--api-version",
      "65.0",
    ]);
  } catch (err) {
    cliFailed = true;
    throw err;
  } finally {
    // The CLI can commit part of a plan before failing. Recover each unique ID.
    const pairs: [FixtureEvent, unknown][] = [];
    for (const event of events) {
      const field = event.object === "Contact" ? "LastName" : "Name";
      const result = await query(
        c,
        `SELECT Id FROM ${event.object} WHERE ${field} = '${event.names[0]}'`,
      ).catch(() => undefined);
      pairs.push([
        event,
        result?.records?.length === 1 ? result.records[0].Id : undefined,
      ]);
    }
    await j.settleAll(pairs).catch((err: unknown) => {
      if (!cliFailed) throw err;
    });
  }
  for (const i of [1, 2]) {
    const { records: rows } = await query(
      c,
      `SELECT Id, (SELECT LastName FROM Contacts) FROM Account WHERE Name = '${j.marker("account" + i)}'`,
    );
    assert.equal(rows.length, 1);
    assert.equal(rows[0].Contacts.records.length, 1);
    assert.ok(
      rows[0].Contacts.records[0].LastName === j.marker("contact" + i),
      "expected linked Contact",
    );
  }
}

export async function rawTrees(c: GateContext) {
  const j = journal(c, "tree-http");
  const post = (records: unknown[]) =>
    candidateRequest(c, "admin", base + "/composite/tree/Account", "POST", {
      records,
    });
  const root = (ref: string, e: FixtureEvent) => ({
    attributes: { type: "Account", referenceId: ref },
    Name: e.names[0],
  });
  const contact = (e: FixtureEvent) => ({
    attributes: { type: "Contact", referenceId: "child" },
    LastName: e.names[0],
  });
  const first = await j.intent("Account", "first"),
    second = await j.intent("Account", "second");
  const child = await j.intent("Contact", "child"),
    opp = await j.intent("Opportunity", "opp");
  const expected = [
    ["first", first],
    ["second", second],
    ["child", child],
    ["opp", opp],
  ] as const;
  let r: Response | undefined;
  try {
    r = await post([
      { ...root("first", first), Contacts: { records: [contact(child)] } },
      {
        ...root("second", second),
        Opportunities: {
          records: [
            {
              attributes: { type: "Opportunity", referenceId: "opp" },
              Name: opp.names[0],
              StageName: "Qualify",
              CloseDate: "2026-12-31",
            },
          ],
        },
      },
    ]);
  } finally {
    await j.settleAll(
      expected.map(([ref, e]) => [
        e,
        r?.body?.results?.find(
          (item: { referenceId: string }) => item.referenceId === ref,
        )?.id,
      ]),
    );
  }
  assert.equal(r.status, 201);
  assert.equal(r.body?.hasErrors, false);
  assert.deepEqual(
    r.body.results.map((item: { referenceId: string }) => item.referenceId),
    expected.map(([ref]) => ref),
  );
  assert.ok(
    r.body.results.every(
      (item: { id?: string }) =>
        typeof item.id === "string" && /^[a-zA-Z0-9]{18}$/.test(item.id),
    ),
  );

  const parent = await j.intent("Account", "rollback"),
    bad = await j.intent("Contact", "bad");
  try {
    r = await post([
      {
        ...root("parent", parent),
        Contacts: { records: [{ ...contact(bad), Bogus: 1 }] },
      },
    ]);
  } finally {
    // settleAll queries both markers and requires zero rows before recording rejection.
    await j.settleAll([
      [parent, undefined],
      [bad, undefined],
    ]);
  }
  assert.equal(r.status, 400);
  assert.equal(r.body?.hasErrors, true);
  assert.equal(r.body.results.length, 1);
  assert.equal(r.body.results[0].referenceId, "child");
  assert.equal(r.body.results[0].errors[0].statusCode, "INVALID_FIELD");

  for (const [event, field] of [
    [parent, "Name"],
    [bad, "LastName"],
  ] as const) {
    const result = await query(
      c,
      `SELECT COUNT() FROM ${event.object} WHERE ${field} = '${event.names[0]}'`,
    );
    assert.equal(result.totalSize, 0);
  }

  const limit = await j.intent("Account", "limit");
  try {
    r = await post(
      Array.from({ length: 201 }, (_, i) => root("flat" + i, limit)),
    );
  } finally {
    await j.absent(limit);
  }
  assert.equal(r.status, 400);
  assert.equal(r.body?.[0]?.errorCode, "LIMIT_EXCEEDED");
}
