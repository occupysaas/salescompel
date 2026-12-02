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
): Promise<void> {
  if (options.scope === "group" && options.group === "browser")
    await provisionSchemaFixtures(c);
}
export async function auditGroupEvidence(
  options: AcceptanceOptions,
  c: GateContext,
  report: unknown,
  audit = verifyOAuthEvidence,
): Promise<void> {
  if (includesGate(options.scope, options.group, "oauth"))
    await audit(c, report);
}
