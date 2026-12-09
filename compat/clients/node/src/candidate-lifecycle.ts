// Plan 30 acceptance: the Recycle Bin, deleted and updated lists, conditional
// requests and limits, through the public JSforce, simple-salesforce and sf
// clients and raw HTTP. Decisions: docs/compat/plan-30-record-lifecycle.md.
// A failure note holds the step, the check and a code, never a name or id.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { recordCli } from "./candidate-opportunity-cli.ts";
import { sfAs } from "./candidate-permissions.ts";
import { lifecycleHttp } from "./candidate-lifecycle-http.ts";

export const lifecycleSteps = [
  "records/lifecycle-jsforce",
  "records/lifecycle-simple-salesforce",
  "records/lifecycle-sf-cli",
  "records/limits-and-conditional",
];
type Row = Record<string, any>;
export interface LifecycleOptions {
  passed: Passed;
  admin: Connection;
  sfEnv: NodeJS.ProcessEnv;
}

/** The note printed when a step fails: static labels and codes only. */
export function failureNote(step: string, check: string, error: unknown) {
  const e = (error ?? {}) as Row;
  const safe = (v: unknown) =>
    typeof v === "number" ||
    (typeof v === "string" && /^[A-Za-z0-9_]{1,64}$/.test(v))
      ? String(v)
      : "";
  const codes = [e.errorCode, e.statusCode, e.code].map(safe).filter(Boolean);
  return `Lifecycle ${step} check ${check}: ${codes.join(" ") || "failed"}`;
}

/** The generous range the lists are asked about: from the later of one day ago and the tenant's earliest date, to a minute ahead. */
export function changeRange(earliest: string, now: number) {
  const colon = earliest.replace(/([+-]\d\d)(\d\d)$/, "$1:$2");
  const first = Date.parse(colon);
  assert.ok(Number.isFinite(first), "earliestDateAvailable parses");
  return {
    start: new Date(Math.max(first, now - 86_400_000)),
    end: new Date(now + 60_000),
  };
}

const flat = <T>(value: T | T[]) => ([] as T[]).concat(value);

async function range(conn: Connection) {
  const now = Date.now();
  const probe = await conn
    .sobject("Account")
    .deleted(new Date(now + 5_000), new Date(now + 60_000));
  const w = changeRange(probe.earliestDateAvailable, now);
  // A purge a moment ago can put the date up to a second ahead: let it pass,
  // so rows deleted next carry a stamp at or after the start.
  const wait = w.start.getTime() - Date.now();
  if (wait > 0) await new Promise((r) => setTimeout(r, wait + 100));
  return w;
}

export async function lifecycleFlows(c: GateContext, o: LifecycleOptions) {
  const state = { step: "start", check: "start" };
  const check = (label: string) => {
    state.check = label;
  };
  const step = async (id: string, perform: () => Promise<void>) => {
    state.step = id;
    state.check = "start";
    try {
      await perform();
    } catch (error) {
      process.stderr.write(failureNote(id, state.check, error) + "\n");
      throw error;
    }
    o.passed(id.replace(/^records\//, ""), "records");
  };
  const token = o.admin.accessToken;
  assert.ok(token, "admin access token");
  const name = (tag: string) => `p30-${c.runId}-${tag}`;
  const make = async (
    tag: string,
    object: "Account" | "Contact",
    data: Row,
  ) => {
    const label = (object === "Contact" ? data.LastName : data.Name) as string;
    const row = await trackFixtureAttempt(
      c.fixtureJournal,
      {
        schemaVersion: 1,
        runId: c.runId,
        operationId: `p30-${tag}`,
        principal: "admin",
        object,
        names: [label, label + " edited"],
        kind: "intent",
      },
      () => o.admin.sobject(object).create(data),
    );
    assert.ok(row.success && row.id);
    return row.id!;
  };
  // Delete what is left, then empty the bin, so nothing outlives the step.
  const discard = async (...ids: string[]) => {
    for (const id of ids)
      await o.admin
        .sobject("Account")
        .destroy(id)
        .catch(() => undefined);
    await o.admin.soap.emptyRecycleBin(ids).catch(() => undefined);
  };
  const scan = (object: string, id: string) =>
    o.admin.query<Row>(
      `SELECT Id, IsDeleted FROM ${object} WHERE Id = '${id}'`,
      {
        scanAll: true,
      },
    );
  const live = (object: string, id: string) =>
    o.admin.query<Row>(
      `SELECT Id, IsDeleted FROM ${object} WHERE Id = '${id}'`,
    );

  await step("records/lifecycle-jsforce", async () => {
    // The window comes first, so the rows made next are stamped inside it.
    check("range");
    const w = await range(o.admin);
    check("create");
    const account = await make("js-account", "Account", { Name: name("js") });
    const contact = await make("js-contact", "Contact", {
      LastName: name("js"),
      AccountId: account,
    });
    const other = await make("js-live", "Account", { Name: name("js-live") });
    try {
      check("updated-lists-live-rows");
      const updated = await o.admin.sobject("Account").updated(w.start, w.end);
      assert.ok(updated.ids.includes(other));
      assert.equal(typeof updated.latestDateCovered, "string");
      check("delete");
      assert.ok((await o.admin.sobject("Account").destroy(account)).success);
      check("query-hides-deleted");
      assert.equal((await live("Account", account)).totalSize, 0);
      assert.equal((await live("Contact", contact)).totalSize, 0);
      check("query-all-finds-both");
      for (const [object, id] of [
        ["Account", account],
        ["Contact", contact],
      ] as const) {
        const rows = await scan(object, id);
        assert.equal(rows.totalSize, 1);
        assert.equal(rows.records[0]!.IsDeleted, true);
      }
      check("deleted-lists-both");
      for (const [object, id] of [
        ["Account", account],
        ["Contact", contact],
      ] as const) {
        const list = await o.admin.sobject(object).deleted(w.start, w.end);
        assert.ok(list.deletedRecords.some((d) => d.id === id));
        assert.equal(typeof list.earliestDateAvailable, "string");
      }
      check("updated-skips-deleted");
      const again = await o.admin.sobject("Account").updated(w.start, w.end);
      assert.ok(!again.ids.includes(account));
      check("soap-undelete");
      const [restored] = flat(await o.admin.soap.undelete([account]));
      assert.equal(restored?.success, true);
      check("query-finds-both-again");
      for (const [object, id] of [
        ["Account", account],
        ["Contact", contact],
      ] as const) {
        const rows = await live(object, id);
        assert.equal(rows.totalSize, 1);
        assert.equal(rows.records[0]!.IsDeleted, false);
      }
      check("soap-empty-recycle-bin");
      assert.ok((await o.admin.sobject("Account").destroy(account)).success);
      const [emptied] = flat(await o.admin.soap.emptyRecycleBin([account]));
      assert.equal(emptied?.success, true);
      assert.equal((await scan("Account", account)).totalSize, 0);
      assert.equal((await scan("Contact", contact)).totalSize, 0);
    } finally {
      await discard(account, other);
    }
  });

  await step("records/lifecycle-simple-salesforce", async () => {
    // The window comes first: a bin purge just before this step can put its
    // start up to a second ahead, and kept must be stamped inside it.
    check("range");
    const w = await range(o.admin);
    check("create");
    const gone = await make("py-gone", "Account", { Name: name("py") });
    const kept = await make("py-live", "Account", { Name: name("py-live") });
    try {
      check("delete");
      assert.ok((await o.admin.sobject("Account").destroy(gone)).success);
      check("probe");
      const out = await pythonProbe(c, token, "--lifecycle", {
        COMPAT_PROBE_BODY: JSON.stringify({
          gone,
          kept,
          start: w.start.toISOString(),
          end: w.end.toISOString(),
        }),
      });
      check("query-all-include-deleted");
      assert.deepEqual(out.all, [{ Id: gone, IsDeleted: true }]);
      assert.equal(out.plain, 0);
      check("deleted");
      assert.ok((out.deleted as string[]).includes(gone));
      check("updated");
      assert.ok((out.updated as string[]).includes(kept));
      assert.ok(!(out.updated as string[]).includes(gone));
    } finally {
      await discard(gone, kept);
    }
  });

  await step("records/lifecycle-sf-cli", async () => {
    check("create");
    const gone = await make("cli-gone", "Account", { Name: name("cli") });
    try {
      check("delete");
      assert.ok((await o.admin.sobject("Account").destroy(gone)).success);
      check("login");
      const env = { ...o.sfEnv, SF_ACCESS_TOKEN: token };
      const sf = await recordCli(
        (args) =>
          sfAs(c, env, args, {
            prefix: "Lifecycle",
            stage: state.step,
            check: state.check,
          }),
        "p30-admin-" + c.runId,
        c.url,
      );
      const soql = `SELECT Id, IsDeleted FROM Account WHERE Id = '${gone}'`;
      check("query-hides-deleted");
      assert.equal((await sf.query(soql)).totalSize, 0);
      check("query-all-rows");
      const rows = await sf.query(soql, ["--all-rows"]);
      assert.equal(rows.totalSize, 1);
      assert.equal(rows.records[0]!.IsDeleted, true);
    } finally {
      await discard(gone);
    }
  });

  await step("records/limits-and-conditional", async () => {
    await lifecycleHttp(c, o.admin, token, name("http"), make, discard, check);
  });
}
