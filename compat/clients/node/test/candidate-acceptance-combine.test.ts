import test from "node:test";
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { mkdtemp, readFile, writeFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { combineGroupReports } from "../src/candidate-acceptance-combine.ts";
import { groupIDs, type GroupID } from "../src/candidate-acceptance-ids.ts";
import { groupGates } from "../src/candidate-acceptance-groups.ts";
import {
  aggregateReport,
  assessCoverage,
  gateIDs,
  newReport,
  requiredCoverage,
  validateAcceptanceReport,
  type AcceptanceReport,
} from "../src/candidate-acceptance-contract.ts";
import { candidateAcceptanceMain } from "../src/candidate-acceptance-command.ts";

function passingGroup(group: GroupID, revision = "a".repeat(40)) {
  const r = newReport(randomBytes(12).toString("hex"), "group", group);
  r.bindings = {
    revision,
    source: "b".repeat(64),
    clean: true,
    locks: { node: "c".repeat(64) },
    tools: { node: "v24.0.0", go: "go1.25.0" },
    binary: "d".repeat(64),
    assets: "e".repeat(64),
  };
  r.startedAt = "2026-12-02T10:00:00.000Z";
  r.finishedAt = "2026-12-02T10:01:00.000Z";
  r.gates = r.gates.map((g) =>
    groupGates(group).includes(g.id)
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
  r.evidence = [{ gate: groupGates(group)[1], sha256: "f".repeat(64) }];
  return aggregateReport(r);
}
const allGroups = () => groupIDs.map((g) => passingGroup(g));

test("all passing groups combine to a passed, eligible full report", () => {
  const inputs = allGroups();
  inputs[1].startedAt = "2026-12-02T09:59:00.000Z";
  inputs[2].finishedAt = "2026-12-02T10:02:00.000Z";
  const before = structuredClone(inputs);
  const r = combineGroupReports(inputs);
  assert.equal(r.scope, "full");
  assert.equal(r.group, undefined);
  assert.equal(r.outcome, "passed");
  assert.equal(r.acceptanceEligible, true);
  assert.deepEqual(
    r.gates.map((g) => g.id),
    gateIDs,
  );
  assert.ok(r.gates.every((g) => g.outcome === "passed"));
  assert.ok(inputs.every((i) => i.runId !== r.runId));
  assert.deepEqual(r.bindings, inputs[0].bindings);
  assert.deepEqual(
    r.evidence,
    inputs.flatMap((i) => i.evidence),
  );
  assert.deepEqual(
    r.groups,
    inputs.map(({ group, runId, outcome }) => ({ group, runId, outcome })),
  );
  assert.equal(r.startedAt, inputs[1].startedAt);
  assert.equal(r.finishedAt, inputs[2].finishedAt);
  assert.deepEqual(inputs, before);
});

test("a missing group yields blocked with that group's gates not-run", () => {
  for (const missing of groupIDs) {
    const r = combineGroupReports(
      allGroups().filter((i) => i.group !== missing),
    );
    assert.equal(r.outcome, "blocked");
    assert.equal(r.acceptanceEligible, false);
    for (const id of groupGates(missing).filter(
      (id) => !["bindings", "cleanup"].includes(id),
    ))
      assert.equal(r.gates.find((g) => g.id === id)!.outcome, "not-run");
    validateAcceptanceReport(r);
  }
});

test("no reports yields a valid blocked full report", () => {
  const r = combineGroupReports([]);
  assert.equal(r.outcome, "blocked");
  assert.equal(r.acceptanceEligible, false);
  assert.ok(r.gates.every((g) => g.outcome === "not-run"));
  assert.deepEqual(r.groups, []);
  validateAcceptanceReport(r);
});

test("a duplicated group is rejected", () => {
  const r = passingGroup("api");
  assert.throws(() => combineGroupReports([r, r]), /^Error: RESULT$/);
});

test("reports from different revisions are rejected", () => {
  assert.throws(
    () =>
      combineGroupReports([
        passingGroup("api"),
        passingGroup("web", "b".repeat(40)),
      ]),
    /^Error: SOURCE$/,
  );
});

test("source, cleanliness, tools, binary and asset mismatches are rejected", () => {
  for (const change of [
    (r: AcceptanceReport) => {
      r.bindings.source = "f".repeat(64);
    },
    (r: AcceptanceReport) => {
      r.bindings.clean = false;
    },
    (r: AcceptanceReport) => {
      r.bindings.tools.node = "v22.0.0";
    },
    (r: AcceptanceReport) => {
      r.bindings.tools.extra = "extra";
    },
    (r: AcceptanceReport) => {
      r.bindings.binary = "f".repeat(64);
    },
    (r: AcceptanceReport) => {
      r.bindings.assets = "f".repeat(64);
    },
  ]) {
    const r = passingGroup("web");
    change(r);
    assert.throws(
      () => combineGroupReports([passingGroup("api"), aggregateReport(r)]),
      /^Error: SOURCE$/,
    );
  }
});

test("tools equality ignores object key order", () => {
  const inputs = allGroups();
  inputs[1].bindings.tools = { go: "go1.25.0", node: "v24.0.0" };
  assert.equal(combineGroupReports(inputs).outcome, "passed");
});

test("invalid reports, unknown groups and non-group scopes are rejected", () => {
  const r = passingGroup("api");
  for (const invalid of [
    { ...r, group: "unknown" },
    { ...r, group: undefined },
    { ...r, outcome: "failed" },
    { ...r, extra: true },
    aggregateReport(newReport("a".repeat(24), "full")),
    aggregateReport(newReport("a".repeat(24), "candidate-only")),
  ])
    assert.throws(
      () => combineGroupReports([invalid as AcceptanceReport]),
      /RESULT/,
    );
});

test("a failed gate in one group makes the combined outcome failed", () => {
  const inputs = allGroups();
  inputs[groupIDs.indexOf("api")].gates.find((g) => g.id === "oauth")!.outcome =
    "failed";
  inputs[groupIDs.indexOf("api")] = aggregateReport(
    inputs[groupIDs.indexOf("api")],
  );
  const r = combineGroupReports(inputs);
  assert.equal(r.outcome, "failed");
  assert.equal(r.acceptanceEligible, false);
  assert.equal(r.gates.find((g) => g.id === "oauth")!.outcome, "failed");
});

test("only the owning group's results supply a gate", () => {
  const inputs = allGroups();
  inputs[0].gates.find((g) => g.id === "oauth")!.outcome = "failed";
  assert.equal(combineGroupReports(inputs).outcome, "passed");
  inputs[groupIDs.indexOf("api")].gates.find((g) => g.id === "oauth")!.outcome =
    "not-run";
  inputs[groupIDs.indexOf("api")] = aggregateReport(
    inputs[groupIDs.indexOf("api")],
  );
  const r = combineGroupReports(inputs);
  assert.equal(r.outcome, "blocked");
  assert.equal(r.gates.find((g) => g.id === "oauth")!.outcome, "not-run");
});

test("bindings and cleanup pass only when every input passes them", () => {
  for (const id of ["bindings", "cleanup"] as const) {
    for (const outcome of ["failed", "blocked", "not-run"] as const) {
      const inputs = allGroups();
      inputs[1].gates.find((g) => g.id === id)!.outcome = outcome;
      inputs[1] = aggregateReport(inputs[1]);
      const r = combineGroupReports(inputs);
      assert.equal(r.gates.find((g) => g.id === id)!.outcome, outcome);
      assert.equal(r.outcome, outcome === "failed" ? "failed" : "blocked");
    }
  }
});

test("combined cleanup requires all verifications and sums counts", () => {
  const inputs = allGroups();
  inputs[0].cleanup.records = 2;
  inputs[1].cleanup.records = 3;
  inputs[1].cleanup.unknownIntents = 1;
  inputs[2].cleanup.verified = false;
  inputs[3].cleanup.processesStopped = false;
  const r = combineGroupReports(inputs.map(aggregateReport));
  assert.deepEqual(r.cleanup, {
    verified: false,
    processesStopped: false,
    records: 5,
    unknownIntents: 1,
    retainedPrincipals: true,
  });
  assert.equal(r.outcome, "blocked");
});

test("combined report validates against the schema", () => {
  const r = combineGroupReports(allGroups());
  validateAcceptanceReport(r);
  assert.throws(
    () =>
      validateAcceptanceReport({
        ...r,
        groups: [{ group: "nope", runId: r.runId, outcome: "passed" }],
      }),
    /RESULT/,
  );
  assert.throws(
    () =>
      validateAcceptanceReport({
        ...r,
        groups: [{ group: "api", runId: "invalid", outcome: "passed" }],
      }),
    /RESULT/,
  );
});

test("combine CLI publishes passed, failed and blocked reports with correct exit codes", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-combine-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  for (const outcome of ["passed", "failed", "blocked"] as const) {
    let inputs = allGroups();
    if (outcome === "blocked") inputs = inputs.slice(1);
    if (outcome === "failed") {
      inputs[0].gates.find((g) => g.id === "database")!.outcome = "failed";
      inputs[0] = aggregateReport(inputs[0]);
    }
    const files = inputs.map((_, i) => join(dir, `${outcome}-${i}.json`));
    await Promise.all(
      inputs.map((r, i) => writeFile(files[i], JSON.stringify(r))),
    );
    const out = join(dir, `${outcome}.json`);
    assert.equal(
      await candidateAcceptanceMain(["combine", "--out", out, ...files], {}),
      { passed: 0, failed: 1, blocked: 2 }[outcome],
    );
    const r = JSON.parse(await readFile(out, "utf8"));
    assert.equal(r.outcome, outcome);
    validateAcceptanceReport(r);
  }
});

test("combine CLI rejects invalid input and publication failures with exit 2", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-combine-invalid-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const invalid = join(dir, "invalid.json");
  const out = join(dir, "out.json");
  for (const content of ["{", "{}", JSON.stringify(passingGroup("api"))]) {
    await writeFile(invalid, content);
    const files = content.startsWith('{"schemaVersion"')
      ? [invalid, invalid]
      : [invalid];
    assert.equal(
      await candidateAcceptanceMain(["combine", "--out", out, ...files], {}),
      2,
    );
    await assert.rejects(readFile(out));
  }
  assert.equal(
    await candidateAcceptanceMain(
      ["combine", "--out", out, join(dir, "missing.json")],
      {},
    ),
    2,
  );
  await writeFile(out, "existing");
  assert.equal(
    await candidateAcceptanceMain(["combine", "--out", out, invalid], {}),
    2,
  );
  assert.equal(await readFile(out, "utf8"), "existing");
  assert.equal(await candidateAcceptanceMain(["combine"], {}), 2);
});

test("preflight-blocked groups remain present without supplying identity", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-preflight-blocked-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const blocked = (group: GroupID) =>
    aggregateReport(newReport(randomBytes(12).toString("hex"), "group", group));
  for (const index of [0, 5, -1]) {
    const inputs = allGroups().map((r, i) =>
      index === -1 || i === index ? blocked(r.group!) : r,
    );
    const before = structuredClone(inputs);
    const files = inputs.map((_, i) => join(dir, `${index}-${i}.json`));
    await Promise.all(
      inputs.map((r, i) => writeFile(files[i], JSON.stringify(r))),
    );
    const out = join(dir, `summary-${index}.json`);
    assert.equal(
      await candidateAcceptanceMain(["combine", "--out", out, ...files], {}),
      2,
    );
    const combined = JSON.parse(await readFile(out, "utf8"));
    validateAcceptanceReport(combined);
    assert.equal(combined.outcome, "blocked");
    assert.equal(combined.acceptanceEligible, false);
    assert.ok(combined.groups);
    assert.equal(combined.groups.length, groupIDs.length);
    assert.deepEqual(
      combined.bindings,
      index === -1
        ? inputs[0].bindings
        : inputs.find((r) => r.bindings.revision)!.bindings,
    );
    for (const input of inputs.filter((r) => !r.bindings.revision)) {
      assert.equal(
        combined.groups.find((g) => g.group === input.group)!.outcome,
        "blocked",
      );
      for (const id of groupGates(input.group!))
        assert.ok(
          ["not-run", "blocked"].includes(
            combined.gates.find((g) => g.id === id)!.outcome,
          ),
        );
    }
    assert.deepEqual(inputs, before);
  }
});

test("combine CLI explains rejections without exposing untrusted values", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-combine-diagnostic-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  let stderr = "";
  t.mock.method(process.stderr, "write", (chunk: string) => {
    stderr += chunk;
    return true;
  });
  const secret = "PRIVATE_TOKEN_DO_NOT_PRINT";
  const cases: [AcceptanceReport[], RegExp][] = [];
  for (const field of ["revision", "source", "binary", "assets"] as const) {
    const inputs = [passingGroup("api"), passingGroup("web")];
    inputs[1].bindings[field] = "f".repeat(field === "revision" ? 40 : 64);
    cases.push([
      inputs,
      new RegExp(`^combine: SOURCE: bindings\\.${field} differs`),
    ]);
  }
  const tools = [passingGroup("api"), passingGroup("web")];
  tools[1].bindings.tools.node = "24.23.0";
  cases.push([tools, /^combine: SOURCE: bindings\.tools\.node differs/]);
  const privateValue = [passingGroup("api"), passingGroup("web")];
  privateValue[1].bindings.tools.node = secret;
  cases.push([privateValue, /^combine: SOURCE: bindings\.tools\.node differs/]);
  const privateKey = [passingGroup("api"), passingGroup("web")];
  privateKey[1].bindings.tools[secret] = secret;
  cases.push([privateKey, /^combine: SOURCE: bindings\.tools/]);
  const duplicate = passingGroup("api");
  cases.push([[duplicate, duplicate], /^combine: RESULT: duplicate group api/]);
  cases.push([
    [{ ...passingGroup("api"), extra: secret } as AcceptanceReport],
    /^combine: RESULT: /,
  ]);
  for (const [index, [inputs, expected]] of cases.entries()) {
    stderr = "";
    const files = inputs.map((_, i) => join(dir, `${index}-${i}.json`));
    await Promise.all(
      inputs.map((r, i) => writeFile(files[i], JSON.stringify(r))),
    );
    const out = join(dir, `summary-${index}.json`);
    assert.equal(
      await candidateAcceptanceMain(["combine", "--out", out, ...files], {}),
      2,
    );
    assert.match(stderr, expected);
    assert.doesNotMatch(stderr, new RegExp(secret));
    await assert.rejects(readFile(out));
  }
});

test("empty preflight bindings cannot promote passed gates into full acceptance", () => {
  const inputs = allGroups();
  inputs[0].bindings = newReport("a".repeat(24), "group", "database").bindings;
  inputs[0] = aggregateReport(inputs[0]);
  assert.equal(inputs[0].outcome, "blocked");
  const combined = combineGroupReports(inputs);
  assert.equal(combined.outcome, "blocked");
  assert.equal(combined.acceptanceEligible, false);
  assert.equal(
    combined.gates.find((g) => g.id === "database")!.outcome,
    "blocked",
  );
  assert.deepEqual(combined.bindings, inputs[1].bindings);
  validateAcceptanceReport(combined);
});
