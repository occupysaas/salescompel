import type { GateID, ParsedResult } from "./candidate-acceptance-contract.ts";
import type { CommandResult } from "./candidate-acceptance-process.ts";
import { mergeGateResults } from "./candidate-acceptance-results.ts";

export const databaseTestArgs = () => [
  "test",
  "-p",
  "1",
  "-race",
  "-count=1",
  "-json",
  "./...",
];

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
      "-json",
      "-run",
      "^TestSearchPerformance$",
      "./internal/platform/",
    ],
    "database",
    { SEARCH_PERF: "1" },
  );
  const performance = await load("go", timing.resultPath, "database");
  // Keep the intentional race skip visible without colliding with the required
  // non-race test identity. Any other skip or failure still fails the gate.
  return mergeGateResults("database", [
    {
      ...race,
      tests: race.tests.map((t) =>
        t.id === "TestSearchPerformance"
          ? { ...t, id: "TestSearchPerformance/race" }
          : t,
      ),
    },
    performance,
  ]);
}
