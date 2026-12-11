import type {
  GateID,
  ParsedResult,
  Scope,
} from "./candidate-acceptance-contract.ts";
import type { CommandResult } from "./candidate-acceptance-process.ts";

export const databaseTestArgs = () => [
  "test",
  "-p",
  "1",
  "-race",
  "-count=1",
  "-timeout",
  "90m",
  "-json",
  "./...",
];

// Go's per-package timeout (internal/platform alone takes over 30 minutes
// under -race, and the whole suite runs one package at a time) must fit
// inside both runner limits and the CI job.
// Budgets are hang guards, not measurements: a slow runner must never reach
// them (AGENTS.md, "Timing in tests").
export function acceptanceBudgetMS(scope: Scope, group?: string): number {
  return (scope === "full" || group === "database" ? 110 : 35) * 60_000;
}
export function databaseCommandTimeout(gate: GateID): number | undefined {
  return gate === "database" ? 100 * 60_000 : undefined;
}

type Command = (
  executable: string,
  argv: string[],
  gate: GateID,
  extra?: NodeJS.ProcessEnv,
) => Promise<CommandResult>;
type Load = (kind: "go", path: string, gate: GateID) => Promise<ParsedResult>;

// The database gate runs the race suite only. Wall-clock performance tests
// (TestSearchPerformance, TestReportPerformance) skip there: CI runners vary in
// size, so a time limit cannot be a merge gate. Run them by hand with
// TIMING_TESTS=1 on a dedicated machine.
export async function runDatabaseTests(
  command: Command,
  load: Load,
): Promise<ParsedResult> {
  const main = await command("go", databaseTestArgs(), "database");
  return load("go", main.resultPath, "database");
}
