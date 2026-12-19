import { readFile } from "node:fs/promises";
import type {
  GateID,
  ParsedResult,
  Scope,
} from "./candidate-acceptance-contract.ts";
import type { CommandResult } from "./candidate-acceptance-process.ts";

import {
  platformPackage,
  type Selection,
} from "./candidate-acceptance-selection.ts";
import {
  isPlatformGate,
  listedTests,
  platformGateOf,
  type PlatformGate,
} from "./candidate-acceptance-platform.ts";

export const databaseTestArgs = (packages: string[], skip?: string) => [
  "test",
  "-p",
  "1",
  "-race",
  "-count=1",
  "-timeout",
  "90m",
  "-json",
  ...(skip ? ["-skip", skip] : []),
  ...packages,
];

// Go's per-package timeout (the suite runs one package at a time under -race) must fit
// inside both runner limits and the CI job.
// Budgets are hang guards, not measurements: a slow runner must never reach
// them (AGENTS.md, "Timing in tests").
export function acceptanceBudgetMS(scope: Scope, group?: string): number {
  return (
    (scope === "full" || group === "database" || isPlatformGate(group)
      ? 110
      : 35) * 60_000
  );
}
export function databaseCommandTimeout(gate: GateID): number | undefined {
  return gate === "database" || isPlatformGate(gate) ? 100 * 60_000 : undefined;
}

type Command = (
  executable: string,
  argv: string[],
  gate: GateID,
  extra?: NodeJS.ProcessEnv,
) => Promise<CommandResult>;
type Load = (kind: "go", path: string, gate: GateID) => Promise<ParsedResult>;

// The database and platform gates run the race suite only. Wall-clock
// performance tests (TestSearchPerformance, TestReportPerformance) skip there:
// CI runners vary in size, so a time limit cannot be a merge gate. Run them by
// hand with TIMING_TESTS=1 on a dedicated machine.
export async function runGoTests(
  gate: "database" | PlatformGate,
  command: Command,
  load: Load,
  selection?: Selection & { runId: string },
): Promise<ParsedResult> {
  let packages = ["./internal/platform"];
  if (selection?.goPackages) {
    packages =
      gate === "database"
        ? selection.goPackages.filter((pkg) => pkg !== platformPackage)
        : selection.goPackages.includes(platformPackage)
          ? packages
          : [];
    if (!packages.length)
      return {
        schemaVersion: 1,
        runId: selection.runId,
        suite: gate,
        complete: true,
        exitCode: 0,
        tests: [],
      };
  } else if (gate === "database") {
    const list = await command("go", ["list", "./..."], gate);
    if (!list.complete || list.exitCode !== 0) throw new Error("PROCESS");
    packages = (await readFile(list.resultPath, "utf8"))
      .split(/\s+/)
      .filter((pkg) => pkg && pkg !== platformPackage);
    if (!packages.length) throw new Error("COVERAGE");
  }
  const args = databaseTestArgs(packages, selection?.goSkip);
  if (gate === "database") {
    const main = await command("go", args, gate);
    return load("go", main.resultPath, gate);
  }
  // Listing with -race builds the same test binary the run below uses.
  const list = await command(
    "go",
    ["test", "-race", "-list", ".", ...packages],
    gate,
  );
  if (!list.complete || list.exitCode !== 0) throw new Error("PROCESS");
  const names = listedTests(await readFile(list.resultPath, "utf8")).filter(
    (name) => platformGateOf(name) === gate,
  );
  if (!names.length) throw new Error("COVERAGE");
  args.splice(-packages.length, 0, "-run", `^(${names.join("|")})$`);
  const main = await command("go", args, gate);
  const parsed = await load("go", main.resultPath, gate);
  // Every listed test must report a result, unless quarantine skipped it.
  const skip = selection?.goSkip && new RegExp(selection.goSkip);
  const reported = new Set(parsed.tests.map((t) => t.id));
  if (names.some((name) => !reported.has(name) && !(skip && skip.test(name))))
    throw new Error("COVERAGE");
  return parsed;
}
