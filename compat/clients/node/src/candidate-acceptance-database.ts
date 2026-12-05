import { readFile } from "node:fs/promises";
import type {
  GateID,
  ParsedResult,
  Scope,
} from "./candidate-acceptance-contract.ts";
import type { CommandResult } from "./candidate-acceptance-process.ts";
import { mergeGateResults } from "./candidate-acceptance-results.ts";

export const databaseTestArgs = () => [
  "test",
  "-p",
  "1",
  "-race",
  "-count=1",
  "-timeout",
  "30m",
  "-json",
  "./...",
];

// Go's per-package timeout must fit inside both runner limits and the CI job.
export function acceptanceBudgetMS(scope: Scope, group?: string): number {
  return (scope === "full" || group === "database" ? 45 : 20) * 60_000;
}
export function databaseCommandTimeout(gate: GateID): number | undefined {
  return gate === "database" ? 35 * 60_000 : undefined;
}

function printPerformanceTimings(text: string, report: (line: string) => void) {
  for (const raw of text.split("\n")) {
    let event: { Action?: string; Test?: string; Output?: unknown };
    try {
      event = JSON.parse(raw);
    } catch {
      continue;
    }
    if (
      event?.Action !== "output" ||
      !["TestSearchPerformance", "TestReportPerformance"].includes(
        event.Test ?? "",
      ) ||
      typeof event.Output !== "string"
    )
      continue;
    for (const line of event.Output.split(/\r?\n/))
      if (/p95=/.test(line)) report(line);
  }
}

type Command = (
  executable: string,
  argv: string[],
  gate: GateID,
  extra?: NodeJS.ProcessEnv,
) => Promise<CommandResult>;
type Load = (kind: "go", path: string, gate: GateID) => Promise<ParsedResult>;

// Both raw Go reports are loaded/bound by the normal runner. Only the focused
// non-race process opts into timing; baseEnvironment remains restrictive.
export async function runDatabaseTests(
  command: Command,
  load: Load,
  output: {
    readOutput?: (path: string) => Promise<string>;
    report?: (line: string) => void;
  } = {},
): Promise<ParsedResult> {
  const main = await command("go", databaseTestArgs(), "database");
  const race = await load("go", main.resultPath, "database");
  const timing = await command(
    "go",
    [
      "test",
      "-p",
      "1",
      "-count=1",
      "-timeout",
      "30m",
      "-json",
      "-run",
      "^(TestSearchPerformance|TestReportPerformance)$",
      "./internal/platform/",
    ],
    "database",
    { SEARCH_PERF: "1" },
  );
  // Print timing-only output before loading the result so a failed proof is
  // visible in Actions too. Raw logs still use the normal bound report path.
  const text = await (output.readOutput ?? ((path) => readFile(path, "utf8")))(
    timing.resultPath,
  );
  printPerformanceTimings(text, output.report ?? console.error);
  const performance = await load("go", timing.resultPath, "database");
  // Keep the intentional race skip visible without colliding with the required
  // non-race test identity. Any other skip or failure still fails the gate.
  return mergeGateResults("database", [
    {
      ...race,
      tests: race.tests.map((t) =>
        ["TestSearchPerformance", "TestReportPerformance"].includes(t.id)
          ? { ...t, id: `${t.id}/race` }
          : t,
      ),
    },
    performance,
  ]);
}
