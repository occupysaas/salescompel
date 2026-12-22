// How long each Go test took, to balance the shards. Times are information:
// no check compares them with a limit (AGENTS.md, "Timing in tests").
import { readdir, readFile, writeFile } from "node:fs/promises";
import { basename, dirname, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { goFailures, goSlowest } from "./candidate-acceptance-go-failures.ts";

export const BIN_SECONDS = 720;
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

export function mergeTimes(parts: Record<string, number>[]): GoTimes {
  const all = Object.assign({}, ...parts) as Record<string, number>;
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

// Usage: candidate-acceptance-go-times.ts <directory> <output>
if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(resolve(process.argv[1])).href
) {
  const [dir, out] = process.argv.slice(2);
  const files = (await readdir(dir, { recursive: true })).filter((f) =>
    basename(f).startsWith("go-times-"),
  );
  const parts = await Promise.all(
    files.map(async (f) => JSON.parse(await readFile(join(dir, f), "utf8"))),
  );
  await writeFile(out, JSON.stringify(mergeTimes(parts), null, 2) + "\n");
}
