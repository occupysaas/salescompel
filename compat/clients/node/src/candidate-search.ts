// Plan 42 public-client proofs, run only by candidate OAuth acceptance in CI.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";
import { runCommand } from "./candidate-acceptance-process.ts";
import { sfAs } from "./candidate-permissions.ts";
import { sharingUser } from "./candidate-sharing.ts";
import {
  searchCleanup,
  restoreSearchAccountDefault,
} from "./candidate-search-diagnostics.ts";
import { ROOT } from "./versions.ts";

type Row = Record<string, any>;
type ViewList = { listviews: { id: string; developerName: string }[] };
type ViewDescription = {
  sobjectType: string;
  columns: { fieldNameOrPath: string }[];
};
type ViewResults = {
  done: boolean;
  records: { columns: { fieldNameOrPath: string; value: unknown }[] }[];
};
export const searchSteps = [
  "search/admin",
  "search/restricted",
  "search/security",
];
export function assertSearchRecords(result: unknown, ids: string[]) {
  assert.ok(result && typeof result === "object");
  const rows = (result as { searchRecords: Row[] }).searchRecords;
  assert.ok(Array.isArray(rows));
  assert.deepEqual(rows.map((r) => r.Id).sort(), [...ids].sort());
  for (const row of rows) {
    assert.equal(typeof row.attributes?.type, "string");
    assert.equal(
      row.attributes.url,
      `/services/data/v65.0/sobjects/${row.attributes.type}/${row.Id}`,
    );
  }
}
async function python(
  c: GateContext,
  token: string,
  command: string,
  term: string,
  query: string,
) {
  let output = "";
  const result = await runCommand(
    {
      executable: c.python,
      argv: [join(ROOT, "compat/clients/python/probe.py"), `--${command}`],
      cwd: c.scratch,
      env: {
        ...c.env,
        COMPAT_PROBE_URL: c.url,
        COMPAT_PROBE_TOKEN: token,
        COMPAT_API_VERSION: "65.0",
        COMPAT_PROBE_TERM: term,
        COMPAT_PROBE_QUERY: query,
        COMPAT_PROBE_PARAMS: JSON.stringify({
          q: term,
          sobject: "Account",
          "Account.fields": "Name",
        }),
      },
      privateOutput: (text) => {
        output = text;
      },
    },
    c.processes,
    "oauth",
  );
  assert.ok(result.complete && result.exitCode === 0, `Python ${command}`);
  return JSON.parse(output);
}
async function fixture(
  c: GateContext,
  conn: Connection,
  object: string,
  data: Row,
  tag: string,
) {
  const row = await trackFixtureAttempt(
    c.fixtureJournal,
    {
      schemaVersion: 1,
      runId: c.runId,
      operationId: `p42-${tag}`,
      principal: "admin",
      object,
      names: [data[object === "Contact" ? "LastName" : "Name"]],
      kind: "intent",
    },
    () => conn.sobject(object).create(data),
  );
  assert.ok(row.success && row.id);
  return row.id!;
}

export async function searchFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1] & { sfEnv: NodeJS.ProcessEnv },
) {
  let step = "setup";
  const restricted = await sharingUser(c, o, "search-restricted");
  const term = `search${c.runId}`;
  const emailTerm = `hidden${c.runId}`;
  const privateTerm = `private${c.runId}`;
  // Hide Email on this disposable tenant's Standard User profile, then restore
  // the grant in finally. The positive Contact-name control proves row access.
  const profile = (await o.admin
    .sobject("User")
    .retrieve(restricted.id)) as Row;
  const sets = await o.admin.query<Row>(
    `SELECT Id FROM PermissionSet WHERE ProfileId = '${profile.ProfileId}'`,
  );
  assert.equal(sets.records.length, 1);
  const grants = await o.admin.query<Row>(
    `SELECT Id, ParentId, SobjectType, Field, PermissionsRead, PermissionsEdit FROM FieldPermissions WHERE ParentId = '${sets.records[0].Id}' AND Field = 'Contact.Email'`,
  );
  assert.equal(grants.records.length, 1);
  const grant = grants.records[0];
  const setDefault = (access: string) =>
    o.command([
      "sharing",
      "set-default",
      "--tenant",
      c.tenants.first,
      "--object",
      "Account",
      "--access",
      access,
    ]);
  let hidden = false;
  try {
    await setDefault("None");
    assert.ok(
      (await o.admin.sobject("FieldPermissions").destroy(String(grant.Id)))
        .success,
    );
    hidden = true;
    const visible = await fixture(
      c,
      restricted.conn,
      "Account",
      { Name: term },
      "visible",
    );
    const privateId = await fixture(
      c,
      o.admin,
      "Account",
      { Name: privateTerm },
      "private",
    );
    const contact = await fixture(
      c,
      o.admin,
      "Contact",
      {
        LastName: `contact${c.runId}`,
        Email: `${emailTerm}@example.invalid`,
        AccountId: visible,
      },
      "email",
    );
    // Journal this shared view before creation, so a later assertion failure
    // still lets acceptance cleanup remove it with the harness admin token.
    const label = `p42 view ${c.runId}`;
    const view = await trackFixtureAttempt(
      c.fixtureJournal,
      {
        schemaVersion: 1,
        runId: c.runId,
        operationId: "p42-view",
        principal: "admin",
        object: "Account",
        resource: "listview",
        names: [label],
        kind: "intent",
      },
      () =>
        o.admin.request<{ id: string }>({
          method: "POST",
          url: "/services/data/v65.0/candidate/sobjects/Account/listviews",
          body: JSON.stringify({
            developerName: `P42_${c.runId}`,
            label,
            visibility: "Everyone",
            filterScope: "Everything",
            filters: [{ field: "Name", operation: "equals", value: term }],
            columns: ["Name"],
            sortField: "Name",
            sortDirection: "ASC",
          }),
          headers: { "Content-Type": "application/json" },
        }),
    );
    for (const [role, conn] of [
      ["admin", o.admin],
      ["restricted", restricted.conn],
    ] as const) {
      step = role;
      const query = `FIND {${term}} RETURNING Account(Id,Name WHERE Name = '${term}')`;
      assertSearchRecords(await conn.search(query), [visible]);
      const alias = `p42-${role}-${c.runId}`;
      const env = { ...o.sfEnv, SF_ACCESS_TOKEN: conn.accessToken! };
      const sf = (args: string[]) =>
        sfAs(c, env, args, { prefix: "Search", stage: step, check: "cli" });
      assert.equal(
        (
          await sf([
            "org",
            "login",
            "access-token",
            "--instance-url",
            c.url,
            "--alias",
            alias,
            "--no-prompt",
          ])
        ).exit,
        0,
      );
      const cli = await sf([
        "data",
        "search",
        "--query",
        query,
        "--target-org",
        alias,
        "--api-version",
        "65.0",
      ]);
      assert.equal(cli.exit, 0);
      // sf exposes its search result as an array; JSforce/REST use the envelope.
      assertSearchRecords(
        Array.isArray(cli.json.result)
          ? { searchRecords: cli.json.result }
          : cli.json.result,
        [visible],
      );
      const views = (await conn.sobject("Account").listviews()) as ViewList;
      const all = views.listviews.find(
        (v) => v.developerName === "AllAccounts",
      );
      assert.ok(all);
      const saved = conn.sobject("Account").listview(view.id);
      const description = (await saved.describe()) as ViewDescription;
      assert.equal(description.sobjectType, "Account");
      assert.ok(
        description.columns.some((col) => col.fieldNameOrPath === "Name"),
      );
      const results = (await saved.results()) as ViewResults;
      assert.equal(results.done, true);
      assert.ok(
        results.records.some((row) =>
          row.columns.some(
            (col) => col.fieldNameOrPath === "Name" && col.value === term,
          ),
        ),
      );
      await conn.query(
        `SELECT Id, Name FROM Account WHERE Id = '${visible}' FOR VIEW`,
      );
      assert.ok((await conn.recent()).some((row) => row.Id === visible));
      // Plan 58: the view date, RecentlyViewed and the used list view.
      const viewed = await conn.query<Record<string, any>>(
        `SELECT Id, Name, Type FROM RecentlyViewed WHERE LastViewedDate != null AND Type IN ('Account') ORDER BY LastViewedDate DESC`,
      );
      assert.equal(viewed.records[0]?.Id, visible);
      const dated = await conn.query<Record<string, any>>(
        `SELECT LastViewedDate, LastReferencedDate FROM Account WHERE Id = '${visible}'`,
      );
      assert.ok(dated.records[0]?.LastViewedDate);
      assert.ok(dated.records[0]?.LastReferencedDate);
      const used = (await conn.request(
        "/services/data/v65.0/sobjects/Account/listviews/recent",
      )) as ViewList;
      assert.ok(used.listviews.some((v) => v.id === view.id));
      for (const command of ["search", "quick-search", "parameterized"]) {
        const result = await python(c, conn.accessToken!, command, term, query);
        // simple-salesforce search/quick_search unwrap searchRecords.
        assertSearchRecords(
          Array.isArray(result) ? { searchRecords: result } : result,
          [visible],
        );
      }
      o.passed(role, "search");
    }
    step = "security";
    for (const [term, id, object] of [
      [emailTerm, contact, "Contact"],
      [privateTerm, privateId, "Account"],
    ]) {
      const query = `FIND {${term}} RETURNING ${object}(Id,Name)`;
      assertSearchRecords(await o.admin.search(query), [id]);
      assertSearchRecords(await restricted.conn.search(query), []);
      for (const command of ["search", "quick-search"]) {
        const result = await python(c, restricted.token, command, term, query);
        assertSearchRecords(
          Array.isArray(result) ? { searchRecords: result } : result,
          [],
        );
      }
      const params = new URLSearchParams({
        q: term,
        sobject: object,
        [`${object}.fields`]: "Name",
      });
      assertSearchRecords(
        await restricted.conn.request(
          `/services/data/v65.0/parameterizedSearch?${params}`,
        ),
        [],
      );
    }
    assertSearchRecords(
      await restricted.conn.search(
        `FIND {contact${c.runId}} RETURNING Contact(Id,Name)`,
      ),
      [contact],
    );
    const fields = (await restricted.conn.sobject("Contact").describe()).fields;
    assert.ok(!fields.some((field) => field.name === "Email"));
    const objects = await o.admin.query<Row>(
      `SELECT Id, ParentId, SobjectType, PermissionsRead, PermissionsCreate, PermissionsEdit, PermissionsDelete, PermissionsViewAllRecords, PermissionsModifyAllRecords FROM ObjectPermissions WHERE ParentId = '${sets.records[0].Id}' AND SobjectType = 'Opportunity'`,
    );
    assert.equal(objects.records.length, 1);
    const permission = objects.records[0];
    assert.ok(
      (
        await o.admin
          .sobject("ObjectPermissions")
          .destroy(String(permission.Id))
      ).success,
    );
    try {
      await assert.rejects(
        restricted.conn.search(`FIND {${term}} RETURNING Opportunity(Id)`),
        (error: any) => error.errorCode === "INVALID_TYPE",
      );
    } finally {
      const { attributes: _attributes, Id: _id, ...data } = permission;
      assert.ok(
        (await o.admin.sobject("ObjectPermissions").create(data)).success,
      );
    }
    assert.ok(
      (
        (await restricted.conn.sobject("Account").listviews()) as ViewList
      ).listviews.some((v) => v.id === view.id),
    );
    const deleted = await o.admin.request<boolean>(
      {
        method: "DELETE",
        url: `/services/data/v65.0/candidate/sobjects/Account/listviews/${view.id}`,
      },
      { noContentResponse: true },
    );
    assert.equal(deleted, true, "shared list view DELETE returns 204");
  } catch (error) {
    console.error(`Search check failed: ${step}`);
    throw error;
  } finally {
    try {
      if (hidden) {
        const { attributes: _attributes, Id: _id, ...data } = grant;
        await searchCleanup("restore-field-permission", async () => {
          assert.ok(
            (await o.admin.sobject("FieldPermissions").create(data)).success,
          );
        });
      }
    } finally {
      await restoreSearchAccountDefault(setDefault);
    }
  }
  o.passed("security", "search");
}
