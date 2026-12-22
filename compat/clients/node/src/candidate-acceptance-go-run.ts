import { readFile } from "node:fs/promises";
import type {
  GateID,
  ParsedResult,
  Scope,
} from "./candidate-acceptance-contract.ts";
import type { CommandResult } from "./candidate-acceptance-process.ts";
import type { Selection } from "./candidate-acceptance-selection.ts";
import {
  binOf,
  binsOf,
  goTimes,
  isGoGate,
  packagesFor,
  planBins,
  type GoGate,
} from "./candidate-acceptance-go-shards.ts";

export const goTestArgs = (
  packages: string[],
  names: string[],
  skip?: string,
) => [
  "test",
  "-p",
  "1",
  "-race",
  "-count=1",
  "-timeout",
  "90m",
  "-json",
  ...(skip ? ["-skip", skip] : []),
  "-run",
  `^(${names.join("|")})$`,
  ...packages,
];

// Go's per-package timeout (a lane runs one package at a time under -race) must fit
// inside both runner limits and the CI job.
// Budgets are hang guards, not measurements: a slow runner must never reach
// them (AGENTS.md, "Timing in tests").
export function acceptanceBudgetMS(scope: Scope, group?: string): number {
  return (scope === "full" || isGoGate(group) ? 110 : 35) * 60_000;
}
export function goCommandTimeout(gate: GateID): number | undefined {
  return isGoGate(gate) ? 100 * 60_000 : undefined;
}

export type Command = (
  executable: string,
  argv: string[],
  gate: GateID,
  extra?: NodeJS.ProcessEnv,
) => Promise<CommandResult>;
export type Load = (
  kind: "go",
  path: string,
  gate: GateID,
) => Promise<ParsedResult>;

/** The names `go test -list .` prints, each with its package. */
export function listedTests(text: string): { pkg: string; name: string }[] {
  const out: { pkg: string; name: string }[] = [];
  let names: string[] = [];
  for (const line of text.split("\n")) {
    if (/^(Test|Example|Fuzz)[\p{L}\p{N}_]*$/u.test(line)) names.push(line);
    const pkg = line.match(/^ok\s+(\S+)/)?.[1];
    if (!pkg) continue;
    out.push(...names.map((name) => ({ pkg, name })));
    names = [];
  }
  // Names without their package line mean output this cannot read.
  if (names.length) throw new Error("RESULT");
  return out;
}

async function allPackages(command: Command, gate: GoGate) {
  const list = await command("go", ["list", "./..."], gate);
  if (!list.complete || list.exitCode !== 0) throw new Error("PROCESS");
  const packages = (await readFile(list.resultPath, "utf8"))
    .split(/\s+/)
    .filter(Boolean);
  if (!packages.length) throw new Error("COVERAGE");
  return packages;
}

// The Go gates run the race suite only. Wall-clock performance tests
// (TestSearchPerformance, TestReportPerformance) skip there: CI runners vary
// in size, so a time limit cannot be a merge gate. Run them by hand with
// TIMING_TESTS=1 on a dedicated machine.
export async function runGoShard(
  gate: GoGate,
  command: Command,
  load: Load,
  lanes: [NodeJS.ProcessEnv, NodeJS.ProcessEnv],
  selection?: Selection & { runId: string },
): Promise<ParsedResult> {
  const plan = planBins(
    goTimes.tests,
    selection?.goShards ?? goTimes.shards,
    selection?.goPackages,
  );
  const packages = selection?.goPackages ?? (await allPackages(command, gate));
  const work: {
    tests: { pkg: string; name: string }[];
    env: NodeJS.ProcessEnv;
  }[] = [];
  // Listing compiles the test binaries, so the lanes list one after the other.
  for (const [lane, bin] of binsOf(gate).entries()) {
    const env = lanes[lane];
    const mine = packagesFor(plan, bin, packages);
    if (!mine.length) continue;
    const list = await command(
      "go",
      ["test", "-race", "-list", ".", ...mine],
      gate,
      env,
    );
    if (!list.complete || list.exitCode !== 0) throw new Error("PROCESS");
    const tests = listedTests(await readFile(list.resultPath, "utf8")).filter(
      ({ pkg, name }) => binOf(plan, pkg, name) === bin,
    );
    if (tests.length) work.push({ tests, env });
  }
  if (!work.length) {
    if (!selection?.goPackages) throw new Error("COVERAGE");
    return {
      schemaVersion: 1,
      runId: selection.runId,
      suite: gate,
      complete: true,
      exitCode: 0,
      tests: [],
    };
  }
  const done = await Promise.all(
    work.map(({ tests, env }) =>
      command(
        "go",
        goTestArgs(
          [...new Set(tests.map((t) => t.pkg))],
          tests.map((t) => t.name),
          selection?.goSkip,
        ),
        gate,
        env,
      ),
    ),
  );
  const results: ParsedResult[] = [];
  // Loading a lane logs its failed tests, so an unreadable lane must not keep
  // the other from being loaded.
  const errors: unknown[] = [];
  for (const { resultPath } of done)
    try {
      results.push(await load("go", resultPath, gate));
    } catch (error) {
      errors.push(error);
    }
  if (errors.length) throw errors[0];
  const parsed: ParsedResult = {
    ...results[0],
    complete: results.every((r) => r.complete),
    exitCode: results.some((r) => r.exitCode !== 0) ? 1 : 0,
    tests: results.flatMap((r) => r.tests),
  };
  // Every listed test must report a result, unless quarantine skipped it.
  const skip = selection?.goSkip && new RegExp(selection.goSkip);
  const reported = new Set(parsed.tests.map((t) => t.id));
  for (const { name } of work.flatMap((w) => w.tests))
    if (!reported.has(name) && !(skip && skip.test(name)))
      throw new Error("COVERAGE");
  return parsed;
}
