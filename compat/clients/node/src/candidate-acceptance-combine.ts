import { randomBytes } from "node:crypto";
import { groupIDs } from "./candidate-acceptance-ids.ts";
import { groupOf } from "./candidate-acceptance-groups.ts";
import {
  aggregateReport,
  newReport,
  validateAcceptanceReport,
  type AcceptanceReport,
  type GateResult,
  type GateID,
} from "./candidate-acceptance-contract.ts";

// Reasons contain fixed field labels and validated group IDs, never input values.
export class CombineRejection extends Error {
  constructor(
    category: "SOURCE" | "RESULT",
    readonly reason: string,
  ) {
    super(category);
  }
}

const preflightBlocked = (r: AcceptanceReport) =>
  r.outcome === "blocked" && r.bindings.revision === "";

function checkIdentity(
  first: AcceptanceReport["bindings"],
  bindings: AcceptanceReport["bindings"],
) {
  if (!bindings.clean)
    throw new CombineRejection("SOURCE", "bindings.clean must be true");
  for (const field of ["revision", "source", "binary", "assets"] as const)
    if (bindings[field] !== first[field])
      throw new CombineRejection("SOURCE", `bindings.${field} differs`);
  const knownTools = [
    "node",
    "python",
    "go",
    "openssl",
    "chromium",
    "postgres",
    "jsforce",
    "@salesforce/cli",
    "@salesforce/plugin-data",
    "@salesforce/plugin-deploy-retrieve",
    "simple-salesforce",
  ];
  for (const key of new Set([
    ...Object.keys(first.tools),
    ...Object.keys(bindings.tools),
  ])) {
    if (first.tools[key] !== bindings.tools[key]) {
      const field = knownTools.includes(key)
        ? `bindings.tools.${key}`
        : "bindings.tools";
      throw new CombineRejection("SOURCE", `${field} differs`);
    }
  }
}

function reportGate(report: AcceptanceReport, id: GateID): GateResult {
  const gate = report.gates.find((g) => g.id === id)!;
  return preflightBlocked(report) && gate.outcome === "passed"
    ? { ...gate, outcome: "blocked" }
    : gate;
}

// A shared gate must pass in every report. Preserve failures ahead of
// blocked/not-run results so one job's failure cannot be hidden by another.
function sharedGate(gates: GateResult[]): GateResult {
  for (const outcome of ["failed", "blocked", "not-run", "passed"] as const) {
    const gate = gates.find((g) => g.outcome === outcome);
    if (gate) return gate;
  }
  throw new Error("RESULT");
}

export function combineGroupReports(
  reports: AcceptanceReport[],
): AcceptanceReport {
  const seen = new Set<string>();
  for (const report of reports) {
    try {
      validateAcceptanceReport(report);
    } catch {
      throw new CombineRejection(
        "RESULT",
        "report schema, outcome or gates invalid",
      );
    }
    if (
      report.scope !== "group" ||
      !report.group ||
      !groupIDs.includes(report.group)
    )
      throw new CombineRejection("RESULT", "report scope or group invalid");
    if (seen.has(report.group))
      throw new CombineRejection("RESULT", `duplicate group ${report.group}`);
    seen.add(report.group);
  }
  const combined = newReport(randomBytes(12).toString("hex"), "full");
  combined.groups = reports.map(({ group, runId, outcome }) => ({
    group: group!,
    runId,
    outcome,
  }));
  if (!reports.length) return aggregateReport(combined);

  const identified = reports.filter((r) => !preflightBlocked(r));
  const first = identified[0]?.bindings;
  if (first) {
    for (const { bindings } of identified) checkIdentity(first, bindings);
    combined.bindings = structuredClone(first);
  }
  combined.gates = combined.gates.map((gate) => {
    if (gate.id === "bindings" || gate.id === "cleanup")
      return structuredClone(
        sharedGate(reports.map((r) => reportGate(r, gate.id))),
      );
    const owner = reports.find((r) => r.group === groupOf(gate.id));
    return owner ? structuredClone(reportGate(owner, gate.id)) : gate;
  });
  combined.cleanup = {
    verified: reports.every((r) => r.cleanup.verified),
    processesStopped: reports.every((r) => r.cleanup.processesStopped),
    records: reports.reduce((sum, r) => sum + r.cleanup.records, 0),
    unknownIntents: reports.reduce(
      (sum, r) => sum + r.cleanup.unknownIntents,
      0,
    ),
    retainedPrincipals: reports.some((r) => r.cleanup.retainedPrincipals),
  };
  combined.evidence = structuredClone(reports.flatMap((r) => r.evidence));
  combined.startedAt = reports.map((r) => r.startedAt).sort()[0];
  combined.finishedAt = reports
    .map((r) => r.finishedAt)
    .sort()
    .at(-1)!;
  return aggregateReport(combined);
}
