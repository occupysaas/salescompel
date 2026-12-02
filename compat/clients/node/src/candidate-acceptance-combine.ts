import { randomBytes } from "node:crypto";
import { isDeepStrictEqual } from "node:util";
import { groupIDs } from "./candidate-acceptance-ids.ts";
import { groupOf } from "./candidate-acceptance-groups.ts";
import {
  aggregateReport,
  newReport,
  validateAcceptanceReport,
  type AcceptanceReport,
  type GateResult,
} from "./candidate-acceptance-contract.ts";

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
    validateAcceptanceReport(report);
    if (
      report.scope !== "group" ||
      !report.group ||
      !groupIDs.includes(report.group) ||
      seen.has(report.group)
    )
      throw new Error("RESULT");
    seen.add(report.group);
  }
  const combined = newReport(randomBytes(12).toString("hex"), "full");
  combined.groups = reports.map(({ group, runId, outcome }) => ({
    group: group!,
    runId,
    outcome,
  }));
  if (!reports.length) return aggregateReport(combined);

  const first = reports[0].bindings;
  for (const { bindings } of reports) {
    if (
      !bindings.clean ||
      bindings.revision !== first.revision ||
      bindings.source !== first.source ||
      !isDeepStrictEqual(bindings.tools, first.tools) ||
      bindings.binary !== first.binary ||
      bindings.assets !== first.assets
    )
      throw new Error("SOURCE");
  }
  combined.bindings = structuredClone(first);
  combined.gates = combined.gates.map((gate) => {
    if (gate.id === "bindings" || gate.id === "cleanup")
      return structuredClone(
        sharedGate(reports.map((r) => r.gates.find((g) => g.id === gate.id)!)),
      );
    const owner = reports.find((r) => r.group === groupOf(gate.id));
    return owner
      ? structuredClone(owner.gates.find((g) => g.id === gate.id)!)
      : gate;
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
