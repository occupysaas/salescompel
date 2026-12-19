import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { join } from "node:path";
import { tmpdir } from "node:os";
import {
  acceptanceGroups,
  groupIDs,
  groupOf,
  groupGates,
  validateGroups,
  includesGate,
  needsServer,
} from "../src/candidate-acceptance-groups.ts";
import {
  aggregateReport,
  assessCoverage,
  gateIDs,
  newReport,
  requiredCoverage,
  scopeGates,
  validateAcceptanceReport,
} from "../src/candidate-acceptance-contract.ts";
import { candidateAcceptanceMain } from "../src/candidate-acceptance-command.ts";

function apiReport() {
  const r = newReport("a".repeat(24), "group", "api");
  r.bindings.clean = true;
  r.gates = r.gates.map((g) =>
    groupGates("api").includes(g.id)
      ? assessCoverage(g.id, {
          schemaVersion: 1,
          runId: r.runId,
          suite: g.id,
          complete: true,
          exitCode: 0,
          tests: requiredCoverage[g.id].map((id) => ({
            id,
            outcome: "passed",
          })),
        })
      : g,
  );
  r.cleanup.verified = r.cleanup.processesStopped = true;
  return r;
}
test("every gate except bindings and cleanup is in exactly one group", () => {
  assert.deepEqual(acceptanceGroups, {
    database: ["database"],
    "platform-1": ["platform-1"],
    "platform-2": ["platform-2"],
    "platform-3": ["platform-3"],
    "platform-4": ["platform-4"],
    lab: ["lab"],
    web: ["web", "preview"],
    clients: ["jsforce", "python", "cli"],
    api: ["oauth", "schema", "restart"],
    browser: ["connected-browser"],
  });
  validateGroups();
  for (const id of gateIDs) {
    const count: number = Object.values(acceptanceGroups)
      .flat()
      .filter((x) => x === id).length;
    if (id === "bindings" || id === "cleanup") {
      assert.equal(groupOf(id), null);
      assert.equal(count, 0);
    } else {
      assert.notEqual(groupOf(id), null);
      assert.equal(count, 1, id);
    }
  }
});
test("validateGroups rejects a duplicated gate", () => {
  assert.throws(() =>
    validateGroups({ ...acceptanceGroups, lab: ["lab", "database"] }),
  );
});
test("validateGroups rejects missing gates and shared gates assigned to groups", () => {
  assert.throws(() =>
    validateGroups({ ...acceptanceGroups, api: ["oauth", "schema"] }),
  );
  assert.throws(() =>
    validateGroups({ ...acceptanceGroups, lab: ["lab", "bindings"] }),
  );
});
test("group scope aggregates only its gates", () => {
  const r = aggregateReport(apiReport());
  assert.equal(r.outcome, "passed");
  assert.equal(r.acceptanceEligible, false);
  assert.deepEqual(scopeGates("group", "api"), [
    "bindings",
    "oauth",
    "schema",
    "restart",
    "cleanup",
  ]);
  validateAcceptanceReport(r);
});
test("group scope fails when a member gate is not-run", () => {
  const r = apiReport();
  r.gates.find((g) => g.id === "restart")!.outcome = "not-run";
  assert.equal(aggregateReport(r).outcome, "blocked");
});
test("group scope preserves failures, cleanup and clean source requirements", () => {
  const r = apiReport();
  r.gates.find((g) => g.id === "oauth")!.outcome = "failed";
  assert.equal(aggregateReport(r).outcome, "failed");
  for (const change of [
    (r: ReturnType<typeof apiReport>) => {
      r.cleanup.verified = false;
    },
    (r: ReturnType<typeof apiReport>) => {
      r.cleanup.processesStopped = false;
    },
    (r: ReturnType<typeof apiReport>) => {
      r.cleanup.unknownIntents = 1;
    },
    (r: ReturnType<typeof apiReport>) => {
      r.bindings.clean = false;
    },
  ]) {
    const report = apiReport();
    change(report);
    assert.equal(aggregateReport(report).outcome, "blocked");
  }
});
test("group reports require a known group and cannot omit a required gate", () => {
  const r = aggregateReport(apiReport());
  const { group, ...missing } = r;
  assert.throws(() => validateAcceptanceReport(missing), /RESULT/);
  assert.throws(
    () => validateAcceptanceReport({ ...r, group: "nope" }),
    /RESULT/,
  );
  assert.throws(() => scopeGates("group"));
  const incomplete = apiReport();
  incomplete.gates = incomplete.gates.filter((g) => g.id !== "restart");
  assert.equal(aggregateReport(incomplete).outcome, "blocked");
});
test("group selection includes only its members and starts only needed servers", () => {
  for (const group of groupIDs) {
    assert.deepEqual(groupGates(group), [
      "bindings",
      ...acceptanceGroups[group],
      "cleanup",
    ]);
    for (const id of gateIDs)
      assert.equal(
        includesGate("group", group, id),
        groupGates(group).includes(id),
      );
    assert.equal(
      needsServer(group),
      ["web", "clients", "api", "browser"].includes(group),
    );
  }
  assert.equal(needsServer(), true);
  assert.deepEqual(scopeGates("full"), gateIDs);
  assert.deepEqual(
    scopeGates("candidate-only"),
    gateIDs.filter(
      (id) =>
        !["database", "lab", "web", "preview"].includes(id) &&
        !id.startsWith("platform-"),
    ),
  );
});
test("command --json prints the group ids", async (t) => {
  let output = "";
  t.mock.method(process.stdout, "write", (chunk: string) => {
    output += chunk;
    return true;
  });
  assert.equal(await candidateAcceptanceMain(["--json"], {}), 0);
  assert.deepEqual(JSON.parse(output), groupIDs);
});
test("command --json refuses an invalid registry", async (t) => {
  const original = acceptanceGroups.lab;
  t.after(() => {
    acceptanceGroups.lab = original;
  });
  acceptanceGroups.lab = ["lab", "database"];
  let output = "";
  t.mock.method(process.stdout, "write", (chunk: string) => {
    output += chunk;
    return true;
  });
  assert.equal(await candidateAcceptanceMain(["--json"], {}), 1);
  assert.equal(output, "");
});
test("command --list prints group members", async (t) => {
  let output = "";
  t.mock.method(process.stdout, "write", (chunk: string) => {
    output += chunk;
    return true;
  });
  assert.equal(await candidateAcceptanceMain(["--list"], {}), 0);
  assert.equal(
    output,
    groupIDs.map((g) => `${g}: ${acceptanceGroups[g].join(" ")}\n`).join(""),
  );
});
test("command rejects an unknown group", async () => {
  assert.equal(
    await candidateAcceptanceMain(
      ["group", "nope", "--out", "/tmp/x.json"],
      {},
    ),
    1,
  );
  assert.equal(await candidateAcceptanceMain(["group", "api"], {}), 1);
});
test("group command publishes its group even when preflight is blocked", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-group-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  for (const selector of [
    ["group", "api"],
    ["--group", "api"],
  ]) {
    const out = join(dir, selector[0] + ".json");
    assert.equal(
      await candidateAcceptanceMain([...selector, "--out", out], {}),
      2,
    );
    const r = JSON.parse(await readFile(out, "utf8"));
    assert.equal(r.scope, "group");
    assert.equal(r.group, "api");
    assert.equal(r.outcome, "blocked");
    validateAcceptanceReport(r);
  }
});

test("schema forbids group identity on full and candidate-only reports", () => {
  for (const scope of ["full", "candidate-only"] as const) {
    const r = newReport("a".repeat(24), scope);
    validateAcceptanceReport(r);
    assert.throws(
      () => validateAcceptanceReport({ ...r, group: "api" }),
      /RESULT/,
    );
  }
});
