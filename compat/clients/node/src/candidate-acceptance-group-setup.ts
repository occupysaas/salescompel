import { ROOT } from "./versions.ts";
import { runCommand } from "./candidate-acceptance-process.ts";
import type { GateID } from "./candidate-acceptance-ids.ts";
import { includesGate } from "./candidate-acceptance-groups.ts";
import type {
  AcceptanceOptions,
  GateContext,
} from "./candidate-acceptance-preflight.ts";
import { provisionSchemaFixtures } from "./candidate-schema-provision.ts";
import { verifyOAuthEvidence } from "./candidate-oauth.ts";

export async function provisionGroupFixtures(
  options: AcceptanceOptions,
  c: GateContext,
  activate: (id: GateID) => void = () => {},
): Promise<void> {
  if (options.scope === "group" && options.group === "browser") {
    activate("connected-browser");
    await provisionSchemaFixtures(c);
  }
}
export async function auditGroupEvidence(
  options: AcceptanceOptions,
  c: GateContext,
  report: unknown,
  audit = verifyOAuthEvidence,
): Promise<void> {
  const runs = (gate: GateID) =>
    includesGate(options.scope, options.group, gate);
  if (runs("oauth") || runs("data")) await audit(c, report);
}

/** Build the same assets in every group before the bindings callback hashes them. */
export async function prepareGroupBindings(
  options: AcceptanceOptions,
  c: GateContext,
  bindCandidate: () => Promise<void>,
): Promise<void> {
  if (options.scope === "group") {
    const result = await runCommand(
      {
        executable: "npm",
        argv: ["--prefix", "web", "run", "build"],
        cwd: ROOT,
        env: c.env,
      },
      c.processes,
      "bindings",
    );
    if (result.exitCode !== 0 || !result.complete)
      throw new Error(
        c.processes.interrupted
          ? "SIGNAL"
          : Date.now() >= c.processes.deadline
            ? "TIMEOUT"
            : "PROCESS",
      );
  }
  await bindCandidate();
}
