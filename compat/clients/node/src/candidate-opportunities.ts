// Public-client opportunity proofs. Assertions are pure and covered offline.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import { join } from "node:path";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";
import { runCommand } from "./candidate-acceptance-process.ts";
import type { SalesforceCli } from "./candidate-oauth-worker-clients.ts";
import { sharingUser } from "./candidate-sharing.ts";
import { withOpportunitySharing } from "./candidate-opportunity-sharing.ts";
import {
  withOpportunityDiagnostics,
  withOpportunityCleanup,
} from "./candidate-opportunity-diagnostics.ts";
import { ROOT } from "./versions.ts";

export const opportunitySteps = [
  "opportunities/jsforce-describe",
  "opportunities/jsforce-path",
  "opportunities/jsforce-contact-roles",
  "opportunities/python-history",
  "opportunities/cli-create",
  "opportunities/history-refused",
  "opportunities/jsforce-account-share",
  "opportunities/python-hierarchy",
];
export const opportunityStages = [
  "Prospecting",
  "Qualification",
  "Needs Analysis",
  "Value Proposition",
  "ID Decision Makers",
  "Perception Analysis",
  "Proposal/Price Quote",
  "Negotiation/Review",
  "Closed Won",
  "Closed Lost",
];
type Row = Record<string, any>;
export function assertStageOrder(values: { value: string }[]) {
  assert.deepEqual(
    values.map((v) => v.value),
    opportunityStages,
  );
}
export function assertOpportunityDescribe(
  opportunity: { fields: Row[] },
  stage: Row,
) {
  for (const name of [
    "Name",
    "AccountId",
    "OwnerId",
    "CloseDate",
    "Amount",
    "StageName",
    "Probability",
    "Type",
    "LeadSource",
    "NextStep",
    "Description",
    "IsClosed",
    "IsWon",
    "ForecastCategoryName",
  ])
    assert.ok(
      opportunity.fields.some((f) => f.name === name),
      name,
    );
  for (const name of ["IsClosed", "IsWon", "ForecastCategoryName"])
    assert.equal(
      opportunity.fields.find((f) => f.name === name)?.createable,
      false,
      name,
    );
  assertStageOrder(
    opportunity.fields.find((f) => f.name === "StageName")!.picklistValues,
  );
  assert.equal(stage.queryable, true);
  assert.equal(stage.createable, false);
}
export function assertPathRecord(
  row: Row,
  stage: string,
  probability: number,
  won = false,
) {
  assert.equal(row.StageName, stage);
  assert.equal(row.Probability, probability);
  assert.equal(row.IsWon, won);
  assert.equal(row.IsClosed, won);
}
export function assertPrimaryRoles(
  result: { records: Row[] },
  primary: string,
) {
  assert.equal(result.records.length, 2);
  assert.deepEqual(
    result.records.filter((r) => r.IsPrimary === true).map((r) => r.Id),
    [primary],
  );
}
export function assertVisible(
  result: { records: Row[]; totalSize: number },
  id: string,
  visible: boolean,
) {
  assert.equal(result.totalSize, visible ? 1 : 0);
  assert.deepEqual(
    result.records.map((r) => r.Id),
    visible ? [id] : [],
  );
}
export function assertRefusal(actual: string, expected: string) {
  assert.equal(actual, expected);
}
export function assertHistoryRows(
  result: { records: Row[] },
  id: string,
  stages: string[],
) {
  assert.equal(result.records.length, stages.length);
  assert.deepEqual(
    result.records.map((r) => r.StageName),
    [...stages].reverse(),
  );
  let previous = Infinity;
  for (const row of result.records) {
    assert.equal(row.OpportunityId, id);
    const time = Date.parse(row.CreatedDate);
    assert.ok(
      Number.isFinite(time) && time <= previous,
      "newest-first history",
    );
    previous = time;
  }
}
const errorCode = async (promise: Promise<unknown>) => {
  try {
    await promise;
    return "none";
  } catch (error) {
    return String((error as { errorCode?: string })?.errorCode ?? "unknown");
  }
};

async function fixture(
  c: GateContext,
  conn: Connection,
  tag: string,
  object: string,
  data: Row,
) {
  const name = data[object === "Contact" ? "LastName" : "Name"] as string;
  const row = await trackFixtureAttempt(
    c.fixtureJournal,
    {
      schemaVersion: 1,
      runId: c.runId,
      operationId: `p38-${tag}`,
      principal: "admin",
      object,
      names: [name],
      kind: "intent",
    },
    () => conn.sobject(object).create(data),
  );
  assert.ok(row.success && row.id);
  return row.id!;
}
async function pythonQuery(c: GateContext, token: string, query: string) {
  let output = "";
  const result = await runCommand(
    {
      executable: c.python,
      argv: [
        join(ROOT, "compat/clients/python/probe.py"),
        "--opportunities-query",
      ],
      cwd: c.scratch,
      env: {
        ...c.env,
        COMPAT_PROBE_URL: c.url,
        COMPAT_PROBE_TOKEN: token,
        COMPAT_API_VERSION: "65.0",
        COMPAT_PROBE_QUERY: query,
      },
      privateOutput: (text) => {
        output = text;
      },
    },
    c.processes,
    "oauth",
  );
  assert.ok(result.complete && result.exitCode === 0);
  return JSON.parse(output) as { records: Row[]; totalSize: number };
}

export async function opportunityFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1] & { sf: SalesforceCli },
) {
  const context = { step: "jsforce-describe", check: "start" };
  return withOpportunityDiagnostics(context, async () => {
    const passed = (id: string) => o.passed(id, "opportunities");
    context.check = "describe-fields-and-stage-flags";
    assertOpportunityDescribe(
      await o.admin.sobject("Opportunity").describe(),
      await o.admin.sobject("OpportunityStage").describe(),
    );
    context.check = "stage-query-order";
    assertStageOrder(
      (
        await o.admin.query<{ ApiName: string }>(
          "SELECT ApiName FROM OpportunityStage ORDER BY SortOrder",
        )
      ).records.map((row) => ({ value: row.ApiName })),
    );
    passed("jsforce-describe");
    context.step = "jsforce-path";
    context.check = "provision-users";
    const owner = await sharingUser(c, o, "opportunity-owner");
    const peer = await sharingUser(c, o, "opportunity-peer");
    const manager = await sharingUser(c, o, "opportunity-manager");
    const name = `p38-${c.runId}`;
    context.check = "create-fixtures";
    const account = await fixture(c, owner.conn, "account", "Account", {
      Name: name + " account",
    });
    const opportunity = await fixture(c, owner.conn, "path", "Opportunity", {
      Name: name,
      AccountId: account,
      CloseDate: "2026-12-31",
      StageName: "Prospecting",
    });
    context.check = "initial-stage-defaults";
    assertPathRecord(
      await owner.conn.sobject("Opportunity").retrieve(opportunity),
      "Prospecting",
      10,
    );
    const stages = [
      "Prospecting",
      "Qualification",
      "Needs Analysis",
      "Closed Won",
    ];
    for (const [stage, probability] of [
      ["Qualification", 10],
      ["Needs Analysis", 20],
      ["Closed Won", 100],
    ] as const) {
      context.check = "update-and-read-" + stage;
      assert.ok(
        (
          await owner.conn
            .sobject("Opportunity")
            .update({ Id: opportunity, StageName: stage })
        ).success,
      );
      assertPathRecord(
        await owner.conn.sobject("Opportunity").retrieve(opportunity),
        stage,
        probability,
        stage === "Closed Won",
      );
    }
    passed("jsforce-path");
    context.step = "jsforce-contact-roles";
    context.check = "create-contacts-and-roles";
    const contacts = [];
    for (const tag of ["one", "two"])
      contacts.push(
        await fixture(c, owner.conn, `contact-${tag}`, "Contact", {
          LastName: name + " " + tag,
          AccountId: account,
        }),
      );
    const roles: string[] = [];
    for (const [i, contact] of contacts.entries()) {
      const role = await owner.conn.sobject("OpportunityContactRole").create({
        OpportunityId: opportunity,
        ContactId: contact,
        Role: "Decision Maker",
        IsPrimary: i === 0,
      });
      assert.ok(role.success && role.id);
      roles.push(role.id!);
    }
    context.check = "switch-primary-and-read-back";
    const roleQuery = `SELECT Id, IsPrimary FROM OpportunityContactRole WHERE OpportunityId = '${opportunity}'`;
    assertPrimaryRoles(await owner.conn.query(roleQuery), roles[0]);
    assert.ok(
      (
        await owner.conn
          .sobject("OpportunityContactRole")
          .update({ Id: roles[1], IsPrimary: true })
      ).success,
    );
    assertPrimaryRoles(await owner.conn.query(roleQuery), roles[1]);
    passed("jsforce-contact-roles");
    context.step = "python-history";
    context.check = "history-count-snapshots-and-order";
    assertHistoryRows(
      await pythonQuery(
        c,
        owner.token,
        `SELECT OpportunityId, StageName, CreatedDate FROM OpportunityHistory WHERE OpportunityId = '${opportunity}' ORDER BY CreatedDate DESC`,
      ),
      opportunity,
      stages,
    );
    passed("python-history");
    context.step = "cli-create";
    context.check = "create-record";
    const cliName = name + " cli";
    const cli = await trackFixtureAttempt(
      c.fixtureJournal,
      {
        schemaVersion: 1,
        runId: c.runId,
        operationId: "p38-cli",
        principal: "admin",
        object: "Opportunity",
        names: [cliName],
        kind: "intent",
      },
      async () => {
        const response = await o.sf([
          "data",
          "create",
          "record",
          "--api-version",
          "65.0",
          "--target-org",
          "oauth-" + c.runId,
          "-s",
          "Opportunity",
          "--values",
          `Name='${cliName}' StageName=Prospecting CloseDate=2026-12-31`,
        ]);
        return response.result as { id: string; success: boolean };
      },
    );
    assert.ok(cli.success && cli.id);
    context.check = "query-round-trip";
    const cliRows = await o.sf([
      "data",
      "query",
      "--api-version",
      "65.0",
      "--target-org",
      "oauth-" + c.runId,
      "--query",
      `SELECT Id, Name, StageName FROM Opportunity WHERE Id = '${cli.id}'`,
    ]);
    assert.ok(cliRows.result);
    assertVisible(
      cliRows.result as { records: Row[]; totalSize: number },
      cli.id,
      true,
    );
    assert.equal(cliRows.result.records[0].Name, cliName);
    assert.equal(cliRows.result.records[0].StageName, "Prospecting");
    passed("cli-create");
    context.step = "history-refused";
    context.check = "history-write-error-code";
    assertRefusal(
      await errorCode(
        owner.conn
          .sobject("OpportunityHistory")
          .create({ OpportunityId: opportunity, StageName: "Prospecting" }),
      ),
      "INVALID_TYPE_FOR_OPERATION",
    );
    passed("history-refused");

    context.step = "jsforce-account-share";
    context.check = "private-default-and-peer-hidden";
    const setDefault = (object: string, access: string) =>
      withOpportunityCleanup(context, `default-${object}-${access}`, () =>
        o.command([
          "sharing",
          "set-default",
          "--tenant",
          c.tenants.first,
          "--object",
          object,
          "--access",
          access,
        ]),
      );
    let share: string | undefined;
    const hierarchy: string[] = [];
    await withOpportunitySharing(
      setDefault,
      async () => {
        const q = `SELECT Id FROM Opportunity WHERE Id = '${opportunity}'`;
        assertVisible(await peer.conn.query(q), opportunity, false);
        try {
          context.check = "account-share-read-grant";
          const r = await owner.conn.sobject("AccountShare").create({
            AccountId: account,
            UserOrGroupId: peer.id,
            AccountAccessLevel: "Read",
            OpportunityAccessLevel: "Read",
          });
          share = r.id;
          assert.ok(r.success && share);
          assertVisible(await peer.conn.query(q), opportunity, true);
          context.check = "peer-update-refused";
          assertRefusal(
            await errorCode(
              peer.conn
                .sobject("Opportunity")
                .update({ Id: opportunity, Amount: 999 }),
            ),
            "INSUFFICIENT_ACCESS_OR_READONLY",
          );
          passed("jsforce-account-share");
        } finally {
          await withOpportunityCleanup(
            context,
            "remove-account-share",
            async () => {
              if (share) {
                assert.ok(
                  (await o.admin.sobject("AccountShare").destroy(share))
                    .success,
                );
                share = undefined;
              }
            },
          );
        }
        context.step = "python-hierarchy";
        context.check = "provision-role-hierarchy";
        for (const tag of ["manager", "rep"]) {
          const role = await o.admin.sobject("UserRole").create({
            Name: `${name} ${tag}`,
            DeveloperName: `p38_${tag}_${c.runId}`,
            ...(hierarchy.length ? { ParentRoleId: hierarchy[0] } : {}),
          });
          assert.ok(role.success && role.id);
          hierarchy.push(role.id!);
        }
        for (const [user, role] of [
          [manager.id, hierarchy[0]],
          [owner.id, hierarchy[1]],
        ])
          assert.ok(
            (
              await o.admin
                .sobject("User")
                .update({ Id: user, UserRoleId: role })
            ).success,
          );
        // Negative controls exclude public/default visibility or an unrelated share.
        context.check = "peer-hidden-and-manager-visible";
        assertVisible(await pythonQuery(c, peer.token, q), opportunity, false);
        assertVisible(
          await pythonQuery(c, manager.token, q),
          opportunity,
          true,
        );
        passed("python-hierarchy");
      },
      () =>
        withOpportunityCleanup(context, "cleanup-share", async () => {
          if (share)
            assert.ok(
              (await o.admin.sobject("AccountShare").destroy(share)).success,
            );
        }),
      () =>
        withOpportunityCleanup(context, "cleanup-role-hierarchy", async () => {
          for (const user of [owner.id, manager.id])
            assert.ok(
              (
                await o.admin
                  .sobject("User")
                  .update({ Id: user, UserRoleId: null })
              ).success,
            );
          for (const role of hierarchy.reverse())
            assert.ok(
              (await o.admin.sobject("UserRole").destroy(role)).success,
            );
        }),
    );
  });
}
