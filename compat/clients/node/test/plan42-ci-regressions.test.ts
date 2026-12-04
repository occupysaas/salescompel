import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, rm, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";
import {
  newReport,
  assessCoverage,
  requiredCoverage,
  aggregateReport,
  publishAcceptanceReport,
} from "../src/candidate-acceptance-contract.ts";
import {
  remember,
  addSecret,
  capturedSecrets,
} from "../src/candidate-oauth-worker-runtime.ts";
import { redactOAuthEvidence } from "../src/candidate-oauth.ts";

test("served describe searchable flags validate for both business and setup objects", async () => {
  const validator = await createCandidateTrafficValidator(
    await loadCandidateOpenAPI(),
  );
  for (const [name, searchable] of [
    ["Account", true],
    ["Contact", true],
    ["Opportunity", true],
    ["User", false],
  ] as const) {
    const object = {
      name,
      label: name,
      fields: [],
      childRelationships: [],
      createable: true,
      updateable: true,
      deletable: true,
      queryable: true,
      searchable,
    };
    const exchange = {
      method: "GET",
      path: `/services/data/v65.0/sobjects/${name}/describe`,
      request: { contentType: null },
      response: {
        status: 200,
        contentType: "application/json",
        body: Buffer.from(JSON.stringify(object)),
      },
    };
    assert.deepEqual(validator.validate(exchange).responseIssues, [], name);
    exchange.response.body = Buffer.from(
      JSON.stringify({ ...object, searchable: "true" }),
    );
    assert.deepEqual(validator.validate(exchange).responseIssues, [
      "response-schema",
    ]);
  }
});

test("database race skip and non-race proof survive actual report publication", async () => {
  const dir = await mkdtemp(join(tmpdir(), "p42-publication-"));
  try {
    let report = newReport("a".repeat(24), "group", "database");
    const gate = assessCoverage("database", {
      schemaVersion: 1,
      runId: report.runId,
      suite: "database",
      complete: true,
      exitCode: 0,
      tests: [
        ...requiredCoverage.database.map((id) => ({
          id,
          outcome: "passed" as const,
        })),
        { id: "TestSearchPerformance/race", outcome: "skipped" },
        { id: "TestReportPerformance/race", outcome: "skipped" },
      ],
    });
    assert.equal(gate.outcome, "passed");
    report.gates[report.gates.findIndex((g) => g.id === "database")] = gate;
    report = aggregateReport(report);
    const path = join(dir, "report.json");
    await publishAcceptanceReport(path, report);
    assert.deepEqual(
      JSON.parse(await readFile(path, "utf8")).gates.find(
        (g: { id: string }) => g.id === "database",
      ).coverage.allowedSkipped,
      ["TestSearchPerformance/race", "TestReportPerformance/race"],
    );
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("CLI diagnostic codes are not OAuth secrets while real authorization codes remain protected", () => {
  const before = capturedSecrets();
  remember({ code: "1", cause: { code: "invalid_grant" } });
  assert.deepEqual(capturedSecrets(), before);
  const code = "p42-actual-authorization-code";
  addSecret(code);
  assert.equal(redactOAuthEvidence(code, capturedSecrets()), "[REDACTED]");
  assert.equal(
    redactOAuthEvidence('{"schemaVersion":1}', capturedSecrets()),
    '{"schemaVersion":1}',
  );
});

test("secret scan diagnostics expose only a fixed label and command filename", async () => {
  const { evidenceScan } =
    await import("../src/candidate-oauth-worker-provision.ts");
  const { writeFile } = await import("node:fs/promises");
  const dir = await mkdtemp(join(tmpdir(), "p42-secret-scan-"));
  const messages: string[] = [];
  const original = console.error;
  try {
    const token = "p42-sensitive-token-must-not-be-logged";
    addSecret(token);
    const name = "command-" + "a".repeat(16);
    await writeFile(join(dir, name), token, { mode: 0o600 });
    console.error = (message: string) => messages.push(message);
    await assert.rejects(
      evidenceScan({
        scratch: dir,
      } as import("../src/candidate-acceptance-preflight.ts").GateContext),
      /ASSERTION/,
    );
    assert.deepEqual(messages, ["OAuth evidence scan failed: " + name]);
    assert.ok(!messages.join().includes(token));
  } finally {
    console.error = original;
    await rm(dir, { recursive: true, force: true });
  }
});

test("search cleanup failures retain their original error and reveal only fixed stage labels", async () => {
  const { searchCleanup } =
    await import("../src/candidate-search-diagnostics.ts");
  const error = new Error("private credential detail");
  for (const step of [
    "restore-field-permission",
    "restore-account-default",
  ] as const) {
    const messages: string[] = [];
    await assert.rejects(
      searchCleanup(
        step,
        async () => {
          throw error;
        },
        (m) => messages.push(m),
      ),
      (e) => e === error,
    );
    assert.deepEqual(messages, ["Search cleanup failed: " + step]);
  }
});
