// Plan 43 public API proofs. Executed only by CI's OAuth acceptance worker.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { sharingUser } from "./candidate-sharing.ts";
import { trackFixtureAttempt } from "./candidate-acceptance-fixtures.ts";
import { runCommand } from "./candidate-acceptance-process.ts";
import { schemaOperation } from "./candidate-schema-runtime.ts";
import { request } from "./candidate-oauth-worker-runtime.ts";
import { ROOT } from "./versions.ts";
import {
  assertPipeline,
  reportsCleanup,
} from "./candidate-reports-assertions.ts";
import type {
  Definition,
  Result,
  DashboardRun,
  Report,
  Dashboard,
  AnalyticsPermissions,
  ReportField,
} from "../../../../web/src/analytics/api.ts";
const root = "/services/data/v65.0/candidate/";
export async function api<T>(
  conn: Connection,
  path: string,
  method = "GET",
  body?: unknown,
): Promise<T> {
  const response = await request(
    conn.instanceUrl + root + path,
    method,
    body as Record<string, unknown> | undefined,
    { Authorization: `Bearer ${conn.accessToken}` },
  );
  if (response.status >= 400) {
    const error = response.json?.[0];
    throw Object.assign(new Error(error?.message ?? "Report API failed"), {
      errorCode: error?.errorCode,
    });
  }
  assert.ok(
    response.status >= 200 && response.status < 300,
    "report API status",
  );
  return response.json as T;
}
const denied = (promise: Promise<unknown>, code: string) =>
  assert.rejects(promise, (e: any) => e.errorCode === code);
export async function reportsFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1],
) {
  const user = await sharingUser(c, o, "reports-viewer");
  const resources: string[] = [];
  const field = `P29_${c.runId.slice(0, 12)}_Report__c`;
  const fieldOp = {
    Tenant: c.tenants.first,
    Kind: "field" as const,
    Object: "Opportunity",
    Name: field,
  };
  const setDefault = (object: string, access: string) =>
    o.command([
      "sharing",
      "set-default",
      "--tenant",
      c.tenants.first,
      "--object",
      object,
      "--access",
      access,
    ]);
  // The operator CLI has no delete-field command. Reuse only the existing
  // disposable fixture remover, restricted to this one run-owned field.
  const removeField = async () => {
    const r = await runCommand(
      {
        executable: "go",
        argv: ["run", "./compat/schemafixture", "metadata-cleanup"],
        cwd: ROOT,
        env: {
          ...c.env,
          MIGRATION_DATABASE_URL: c.database,
          CANDIDATE_DISPOSABLE: "yes",
          CANDIDATE_RUN_ID: c.runId,
          CANDIDATE_SCHEMA_OPERATIONS: JSON.stringify([fieldOp]),
        },
        privateOutput: () => {},
      },
      c.processes,
      "oauth",
    );
    assert.ok(r.complete && r.exitCode === 0, "remove report filter field");
  };
  let fieldAttempted = false;
  const create = async (conn: Connection, kind: string, body: unknown) => {
    const row = await api<{ id: string }>(conn, kind, "POST", body);
    resources.push(`${kind}/${row.id}`);
    assert.match(
      row.id,
      kind === "reports" ? /^00O[A-Za-z0-9]{15}$/ : /^01Z[A-Za-z0-9]{15}$/,
    );
    return row.id;
  };
  const definition: Definition = {
    object: "Opportunity",
    format: "Summary",
    columns: ["Name", "StageName", "Amount"],
    scope: "Everything",
    groupings: [{ path: "StageName", order: "ASC" }],
    measures: [{ path: "Amount", function: "SUM" }],
    showDetails: false,
  };
  const reportBody = (tag: string, folder = "Private") => ({
    label: `Pipeline by stage ${tag} ${c.runId}`,
    developerName: `P43_${tag}_${c.runId}`,
    folder,
    definition,
  });
  try {
    await setDefault("Account", "None");
    await setDefault("Opportunity", "None");
    // Seed each active stage with a non-null amount. Earlier acceptance flows
    // leave null-Amount opportunities; this proof compares decimal sums rather
    // than conflating SQL SUM(null) with a report's zero-valued empty sum.
    const describe = await o.admin.sobject("Opportunity").describe();
    const stages = describe.fields.find(
      (f) => f.name === "StageName",
    )?.picklistValues;
    assert.ok(stages?.length);
    const fixtures: [string, Connection, string, string][] = [
      ["admin", o.admin, "Qualify", "200.20"],
      ["restricted", user.conn, "Propose", "100.10"],
      ...stages
        .filter((s) => s.active)
        .map((s, i): [string, Connection, string, string] => [
          `stage${i}`,
          o.admin,
          s.value,
          "0",
        ]),
    ];
    // Distinct owners prove row visibility affects both outputs.
    for (const [tag, conn, stage, amount] of fixtures) {
      const name = `p43 ${tag} ${c.runId}`;
      const row = await trackFixtureAttempt(
        c.fixtureJournal,
        {
          schemaVersion: 1,
          runId: c.runId,
          operationId: `p43-${tag}`,
          principal: "admin",
          object: "Opportunity",
          names: [name],
          kind: "intent",
        },
        () =>
          conn.sobject("Opportunity").create({
            Name: name,
            StageName: stage,
            CloseDate: "2026-12-31",
            Amount: amount,
          }),
      );
      assert.ok(row.success && row.id);
    }
    const publicReport = await create(
      o.admin,
      "reports",
      reportBody("public", "Public"),
    );
    const components = [
      { type: "Metric", reportId: publicReport, measure: 0 },
      { type: "Metric", reportId: publicReport, measure: -1 },
    ];
    const dashboard = await create(o.admin, "dashboards", {
      label: `Pipeline dashboard ${c.runId}`,
      developerName: `P43_D_${c.runId}`,
      folder: "Public",
      components,
    });
    const privateDashboard = await create(o.admin, "dashboards", {
      label: `Private dashboard ${c.runId}`,
      developerName: `P43_Private_${c.runId}`,
      folder: "Private",
      components,
    });
    const totals: number[] = [];
    for (const [role, conn] of [
      ["admin", o.admin],
      ["restricted", user.conn],
    ] as const) {
      const permissions = await api<AnalyticsPermissions>(
        conn,
        "analytics/permissions",
      );
      assert.equal(permissions.runReports, true);
      assert.equal(permissions.createCustomizeReports, true);
      assert.equal(permissions.createCustomizeDashboards, role === "admin");
      assert.ok(
        (await api<Report[]>(conn, "reports?folder=Public")).some(
          (r) => r.id === publicReport,
        ),
      );
      assert.ok(
        (await api<Dashboard[]>(conn, "dashboards?folder=Public")).some(
          (d) => d.id === dashboard,
        ),
      );
      const id = await create(conn, "reports", reportBody(role));
      const path = `reports/${id}`;
      assert.equal(
        (await api<Report>(conn, path)).definition.format,
        "Summary",
      );
      await api(conn, path, "PATCH", { description: "Updated pipeline" });
      assert.equal(
        (await api<Report>(conn, path)).description,
        "Updated pipeline",
      );
      assert.ok(
        (
          await api<ReportField[]>(conn, "reports/fields?object=Opportunity")
        ).some((f) => f.path === "Amount"),
      );
      const run = await api<Result>(conn, `${path}/run`, "POST");
      const preview = await api<Result>(
        conn,
        "reports/run",
        "POST",
        definition,
      );
      assert.deepEqual(preview.total, run.total);
      const query = await conn.query<any>(
        "SELECT StageName, COUNT(Id), SUM(Amount) FROM Opportunity GROUP BY StageName",
      );
      const total = await conn.query<any>(
        "SELECT COUNT(Id), SUM(Amount) FROM Opportunity",
      );
      const dash = await api<DashboardRun>(
        conn,
        `dashboards/${dashboard}/run`,
        "POST",
      );
      assertPipeline(run, query.records, total.records[0], dash.components[0]);
      assert.equal(dash.components[1].status, "ok");
      assert.equal(dash.components[1].value, String(total.records[0].expr0));
      totals.push(run.total.count);
      await api(conn, path, "DELETE");
      resources.splice(resources.indexOf(path), 1);
      await denied(api(conn, path), "NOT_FOUND");
      o.passed(role, "reports");
    }
    assert.ok(totals[0] > totals[1], "restricted viewer has fewer records");
    await api(o.admin, `dashboards/${dashboard}`, "PATCH", {
      description: "Updated dashboard",
    });
    assert.equal(
      (await api<Dashboard>(o.admin, `dashboards/${dashboard}`)).description,
      "Updated dashboard",
    );
    const privateReport = await create(
      o.admin,
      "reports",
      reportBody("private"),
    );
    for (const path of [
      `reports/${privateReport}`,
      `dashboards/${privateDashboard}`,
    ]) {
      await denied(api(user.conn, path), "NOT_FOUND");
      await denied(api(user.conn, `${path}/run`, "POST"), "NOT_FOUND");
    }
    await denied(
      api(user.conn, "reports", "POST", reportBody("refused", "Public")),
      "INSUFFICIENT_ACCESS",
    );
    await denied(
      api(user.conn, `reports/${publicReport}`, "PATCH", { label: "Refused" }),
      "INSUFFICIENT_ACCESS",
    );
    await denied(
      api(user.conn, `reports/${publicReport}`, "DELETE"),
      "INSUFFICIENT_ACCESS",
    );
    await denied(
      api(user.conn, "dashboards", "POST", {
        label: "Refused",
        developerName: `Refused_${c.runId}`,
        folder: "Private",
        components,
      }),
      "INSUFFICIENT_ACCESS",
    );
    for (const method of ["PATCH", "DELETE"])
      await denied(
        api(
          user.conn,
          `dashboards/${dashboard}`,
          method,
          method === "PATCH" ? { label: "Refused" } : undefined,
        ),
        "INSUFFICIENT_ACCESS",
      );
    o.passed("folders", "reports");
    fieldAttempted = true;
    await schemaOperation(c, fieldOp, [
      "schema",
      "field",
      "create",
      "--tenant",
      c.tenants.first,
      "--object",
      "Opportunity",
      "--name",
      field,
      "--label",
      "Pipeline filter",
      "--type",
      "Text",
      "--length",
      "80",
    ]);
    const broken = await create(o.admin, "reports", {
      ...reportBody("broken"),
      definition: {
        ...definition,
        filters: [
          { field, operation: "equals", value: "private-filter-literal" },
        ],
      },
    });
    await api(o.admin, `reports/${broken}/run`, "POST");
    await removeField();
    await assert.rejects(
      api(o.admin, `reports/${broken}/run`, "POST"),
      (e: any) =>
        e.errorCode === "INVALID_FIELD" &&
        e.message ===
          `The column ${field} is no longer available. Edit the report to remove it.` &&
        !e.message.includes("private-filter-literal"),
    );
    o.passed("broken-filter", "reports");
  } finally {
    await reportsCleanup([
      [
        "resources",
        () =>
          reportsCleanup(
            resources
              .reverse()
              .map((path) => ["resources", () => api(o.admin, path, "DELETE")]),
          ),
      ],
      [
        "field",
        async () => {
          if (fieldAttempted) await removeField();
        },
      ],
      ["opportunity-default", () => setDefault("Opportunity", "Edit")],
      ["account-default", () => setDefault("Account", "Edit")],
    ]);
  }
}
