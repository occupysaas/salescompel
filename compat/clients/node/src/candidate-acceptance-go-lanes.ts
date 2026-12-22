import { randomBytes } from "node:crypto";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { ParsedResult } from "./candidate-acceptance-contract.ts";
import type { Selection } from "./candidate-acceptance-selection.ts";
import type { GoGate } from "./candidate-acceptance-go-shards.ts";
import {
  runGoShard,
  type Command,
  type Load,
} from "./candidate-acceptance-go-run.ts";
import { mergeGateResults } from "./candidate-acceptance-results.ts";
import { stepResult } from "./candidate-acceptance-clients.ts";
import { schemaFixture } from "./candidate-schema-runtime.ts";

/** A second migrated database for the lane that runs beside the first. */
async function secondLane(c: GateContext, fixture: typeof schemaFixture) {
  const runId = randomBytes(12).toString("hex"),
    root = { database: c.database, runId };
  const { url } = JSON.parse(await fixture(c, "lane-create", root));
  const drop = async () => {
    await fixture(c, "lane-drop", root);
    await fixture(c, "roles-cleanup", root);
  };
  try {
    const urls = JSON.parse(
      await fixture(c, "bootstrap", { database: url, runId }),
    );
    const env: NodeJS.ProcessEnv = {
      DATABASE_URL: url,
      TEST_DATABASE_URL: url,
      MIGRATION_DATABASE_URL: url,
      TEST_RECORDS_URL: urls.records,
      TEST_IDENTITY_URL: urls.identity,
    };
    return { env, drop };
  } catch (error) {
    await drop();
    throw error;
  }
}

export async function runGoGate(
  c: GateContext,
  gate: GoGate,
  command: Command,
  load: Load,
  selection: Selection,
  fixture = schemaFixture,
): Promise<ParsedResult> {
  const lane = await secondLane(c, fixture);
  let parsed: ParsedResult;
  try {
    parsed = await runGoShard(gate, command, load, [{}, lane.env], {
      ...selection,
      runId: c.runId,
    });
  } finally {
    // An interrupted run may not start commands; the runner's database goes
    // away with it.
    if (!c.processes.interrupted) await lane.drop();
  }
  if (gate !== "go-1") return parsed;
  const vet = await command("go", ["vet", "./..."], gate);
  if (vet.exitCode !== 0 || !vet.complete) throw new Error("PROCESS");
  return mergeGateResults(gate, [parsed, stepResult(c, gate, ["go/vet"])]);
}
