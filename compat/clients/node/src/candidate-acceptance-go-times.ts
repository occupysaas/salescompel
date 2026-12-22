// How long each Go test took, to balance the shards. Times are information:
// no check compares them with a limit (AGENTS.md, "Timing in tests").
import { readdir, readFile, writeFile } from "node:fs/promises";
import { basename, dirname, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { goFailures, goSlowest } from "./candidate-acceptance-go-failures.ts";

// The target of a lane, in seconds of a fast runner with one lane. On CI the
// two lanes of a job take 1.3 to 2.1 times as long, so a job takes about 10 to
// 15 minutes of testing.
export const BIN_SECONDS = 450;
export const LANES = 2;

export interface GoTimes {
  shards: number;
  tests: Record<string, number>;
}

/** Seconds of each passed top-level test, by "<package> <Test>". */
export function goTestTimes(text: string): Record<string, number> {
  const times: Record<string, number> = {};
  for (const line of text.split("\n")) {
    let e: {
      Action?: string;
      Package?: string;
      Test?: string;
      Elapsed?: number;
    } | null;
    try {
      e = JSON.parse(line);
    } catch {
      continue;
    }
    if (e?.Action !== "pass" || !e.Package || !e.Test || e.Test.includes("/"))
      continue;
    times[`${e.Package} ${e.Test}`] = e.Elapsed ?? 0;
  }
  return times;
}

/** How many times slower a runner was than the recorded times, by the median
 * test. Runners differ by a factor of two, and a slow one would otherwise make
 * its own tests look twice as long as everyone else's. */
function slowness(
  part: Record<string, number>,
  recorded: Record<string, number>,
): number {
  const ratios = Object.entries(part)
    .filter(([name, seconds]) => seconds >= 1 && recorded[name] >= 1)
    .map(([name, seconds]) => seconds / recorded[name])
    .sort((a, b) => a - b);
  // Too few known tests say little about the runner.
  return ratios.length < 10 ? 1 : ratios[Math.floor(ratios.length / 2)];
}

/** Merges the times of a run's groups. recorded holds the times so far. */
export function mergeTimes(
  parts: Record<string, number>[],
  recorded: Record<string, number> = {},
): GoTimes {
  const all: Record<string, number> = {};
  for (const part of parts) {
    const factor = slowness(part, recorded);
    for (const [name, seconds] of Object.entries(part))
      all[name] = seconds / factor;
  }
  const names = Object.keys(all).sort();
  if (!names.length) throw new Error("RESULT");
  const total = names.reduce((sum, name) => sum + all[name], 0);
  return {
    shards: Math.max(1, Math.ceil(total / (BIN_SECONDS * LANES))),
    tests: Object.fromEntries(
      names.map((name) => [name, Math.round(all[name] * 10) / 10]),
    ),
  };
}

// The combine job reads every acceptance-*.json as a report, so the times
// need another prefix.
export const timesPath = (report: string) =>
  join(dirname(report), `go-times-${basename(report)}`);

/** Logs a `go test -json` stream's failures and slowest tests, and adds its
 * times to the file beside the group's report. */
export async function reportGo(report: string, text: string) {
  for (const line of [...goFailures(text), ...goSlowest(text)])
    console.error(line);
  const path = timesPath(report);
  const earlier = await readFile(path, "utf8").then(JSON.parse, () => ({}));
  await writeFile(
    path,
    JSON.stringify({ ...earlier, ...goTestTimes(text) }) + "\n",
  );
}

/** The times of a downloaded run's Go groups. A run that selected fewer groups
 * would shrink the file, so each of go-1 to go-<shards> must be there. */
export async function runTimes(
  dir: string,
  shards: number,
): Promise<Record<string, number>[]> {
  const files = (await readdir(dir, { recursive: true })).filter((f) =>
    basename(f).startsWith("go-times-"),
  );
  return Promise.all(
    Array.from({ length: shards }, async (_, i) => {
      const name = `go-times-acceptance-go-${i + 1}.json`;
      const file = files.find((f) => basename(f) === name);
      if (!file) throw new Error(`the run has no times for go-${i + 1}`);
      return JSON.parse(await readFile(join(dir, file), "utf8"));
    }),
  );
}

// Usage: candidate-acceptance-go-times.ts <directory> <times file>
if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(resolve(process.argv[1])).href
) {
  const [dir, out] = process.argv.slice(2);
  const recorded: GoTimes = JSON.parse(await readFile(out, "utf8"));
  const parts = await runTimes(dir, recorded.shards);
  await writeFile(
    out,
    JSON.stringify(mergeTimes(parts, recorded.tests), null, 2) + "\n",
  );
}
