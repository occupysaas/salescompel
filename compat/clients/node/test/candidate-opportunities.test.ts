import test from "node:test";
import assert from "node:assert/strict";

const ids = [
  "jsforce-describe",
  "jsforce-path",
  "jsforce-contact-roles",
  "python-history",
  "cli-create",
  "history-refused",
  "jsforce-account-share",
  "python-hierarchy",
].map((s) => `opportunities/${s}`);

test("opportunity proof IDs and browser journeys are mandatory", async () => {
  const { requiredCoverage, assessCoverage } =
    await import("../src/candidate-acceptance-contract.ts");
  for (const id of ids) assert.ok(requiredCoverage.oauth.includes(id), id);
  for (const name of [
    "opportunity journey en_US",
    "opportunity journey iw",
    "opportunity read-only path",
  ])
    assert.ok(requiredCoverage["connected-browser"].includes(name));
  const base = {
    schemaVersion: 1 as const,
    runId: "a".repeat(24),
    suite: "oauth" as const,
    complete: true,
    exitCode: 0,
    tests: requiredCoverage.oauth.map((id) => ({
      id,
      outcome: "passed" as const,
    })),
  };
  for (const id of ids) {
    assert.equal(
      assessCoverage("oauth", {
        ...base,
        tests: base.tests.filter((t) => t.id !== id),
      }).outcome,
      "failed",
    );
    assert.equal(
      assessCoverage("oauth", {
        ...base,
        tests: base.tests.map((t) =>
          t.id === id ? { ...t, outcome: "skipped" as const } : t,
        ),
      }).outcome,
      "failed",
    );
  }
  assert.deepEqual(
    (await import("../src/candidate-opportunities.ts")).opportunitySteps,
    ids,
  );
});

test("stage order rejects missing, reordered and unexpected picklist values", async () => {
  const { assertStageOrder } =
    await import("../src/candidate-opportunities.ts");
  const stages = [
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
  ].map((value) => ({ value }));
  assert.doesNotThrow(() => assertStageOrder(stages));
  for (const bad of [
    stages.slice(1),
    [...stages].reverse(),
    [...stages, { value: "Unknown" }],
  ])
    assert.throws(() => assertStageOrder(bad));
});

test("history checks exact snapshots, count and newest-first dates", async () => {
  const { assertHistoryRows } =
    await import("../src/candidate-opportunities.ts");
  const stages = [
    "Prospecting",
    "Qualification",
    "Needs Analysis",
    "Closed Won",
  ];
  const records = [...stages].reverse().map((StageName, i) => ({
    OpportunityId: "opp",
    StageName,
    CreatedDate: `2026-12-0${4 - i}T00:00:00Z`,
  }));
  assert.doesNotThrow(() => assertHistoryRows({ records }, "opp", stages));
  for (const bad of [
    records.slice(1),
    [...records, records[0]],
    [...records].reverse(),
    records.map((r) => ({ ...r, OpportunityId: "wrong" })),
    records.map((r) => ({ ...r, CreatedDate: "invalid" })),
  ])
    assert.throws(() => assertHistoryRows({ records: bad }, "opp", stages));
});

test("path defaults, primary switch, query visibility and refusal are strict", async () => {
  const h = await import("../src/candidate-opportunities.ts");
  assert.doesNotThrow(() =>
    h.assertPathRecord(
      {
        StageName: "Closed Won",
        Probability: 100,
        IsWon: true,
        IsClosed: true,
      },
      "Closed Won",
      100,
      true,
    ),
  );
  assert.throws(() =>
    h.assertPathRecord(
      { StageName: "Closed Won", Probability: 90, IsWon: true, IsClosed: true },
      "Closed Won",
      100,
      true,
    ),
  );
  const roles = {
    records: [
      { Id: "a", IsPrimary: false },
      { Id: "b", IsPrimary: true },
    ],
  };
  assert.doesNotThrow(() => h.assertPrimaryRoles(roles, "b"));
  assert.throws(() =>
    h.assertPrimaryRoles(
      { records: roles.records.map((r) => ({ ...r, IsPrimary: true })) },
      "b",
    ),
  );
  assert.throws(() => h.assertPrimaryRoles(roles, "a"));
  assert.doesNotThrow(() =>
    h.assertVisible({ totalSize: 1, records: [{ Id: "opp" }] }, "opp", true),
  );
  assert.doesNotThrow(() =>
    h.assertVisible({ totalSize: 0, records: [] }, "opp", false),
  );
  assert.throws(() =>
    h.assertVisible({ totalSize: 1, records: [{ Id: "other" }] }, "opp", true),
  );
  assert.doesNotThrow(() =>
    h.assertRefusal("INVALID_TYPE_FOR_OPERATION", "INVALID_TYPE_FOR_OPERATION"),
  );
  assert.throws(() => h.assertRefusal("none", "INVALID_TYPE_FOR_OPERATION"));
});

test("describe requires D38 fields, derived write flags and read-only queryable stages", async () => {
  const { assertOpportunityDescribe } =
    await import("../src/candidate-opportunities.ts");
  const names = [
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
  ];
  const stages = [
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
  const fields = names.map((name) => ({
    name,
    createable: !["IsClosed", "IsWon", "ForecastCategoryName"].includes(name),
    picklistValues:
      name === "StageName" ? stages.map((value) => ({ value })) : [],
  }));
  const stage = { queryable: true, createable: false };
  assert.doesNotThrow(() => assertOpportunityDescribe({ fields }, stage));
  assert.throws(() =>
    assertOpportunityDescribe({ fields: fields.slice(1) }, stage),
  );
  assert.throws(() =>
    assertOpportunityDescribe(
      { fields: fields.map((f) => ({ ...f, createable: true })) },
      stage,
    ),
  );
  assert.throws(() =>
    assertOpportunityDescribe({ fields }, { ...stage, queryable: false }),
  );
  assert.throws(() =>
    assertOpportunityDescribe({ fields }, { ...stage, createable: true }),
  );
});

test("opportunity failures report the current step and check without exception secrets", async () => {
  const { withOpportunityDiagnostics } =
    await import("../src/candidate-opportunity-diagnostics.ts");
  const context = { step: "jsforce-path", check: "probability-default" };
  const messages: string[] = [];
  const failure = new Error("synthetic-token-must-stay-private");
  await assert.rejects(
    withOpportunityDiagnostics(
      context,
      async () => {
        context.step = "python-history";
        context.check = "history-order";
        throw failure;
      },
      (message) => messages.push(message),
    ),
    (error) => error === failure,
  );
  assert.deepEqual(messages, [
    "Opportunity check failed: python-history history-order",
  ]);
  assert.ok(!messages.join().includes(failure.message));
  assert.equal(
    await withOpportunityDiagnostics(
      context,
      async () => 42,
      (message) => messages.push(message),
    ),
    42,
  );
  assert.equal(messages.length, 1);
});

test("cleanup diagnostics preserve the failed proof unless cleanup itself fails", async () => {
  const { withOpportunityCleanup, withOpportunityDiagnostics } =
    await import("../src/candidate-opportunity-diagnostics.ts");
  for (const cleanupFails of [false, true]) {
    const context = {
      step: "jsforce-account-share",
      check: "peer-update-refused",
    };
    const messages: string[] = [];
    const proof = new Error("private proof detail"),
      cleanup = new Error("private cleanup detail");
    await assert.rejects(
      withOpportunityDiagnostics(
        context,
        async () => {
          try {
            throw proof;
          } finally {
            await withOpportunityCleanup(context, "remove-share", async () => {
              if (cleanupFails) throw cleanup;
            });
          }
        },
        (message) => messages.push(message),
      ),
      (error) => error === (cleanupFails ? cleanup : proof),
    );
    assert.deepEqual(messages, [
      `Opportunity check failed: jsforce-account-share ${cleanupFails ? "remove-share" : "peer-update-refused"}`,
    ]);
  }
});
