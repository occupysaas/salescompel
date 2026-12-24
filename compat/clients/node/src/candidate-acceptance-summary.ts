// Prints a full run's group times and slowest Go tests as Markdown. This is
// information only: nothing compares the times with a limit.
import { readdir, readFile } from "node:fs/promises";
import { basename, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

interface GroupReport {
  group?: string;
  startedAt: string;
  finishedAt: string;
}

export function summary(
  reports: GroupReport[],
  times: Record<string, number>[],
  count = 15,
): string {
  const table = (head: string, unit: string, rows: [string, number][]) => [
    `| ${head} | ${unit} |`,
    "| --- | ---: |",
    ...rows
      .sort((a, b) => b[1] - a[1])
      .slice(0, count)
      .map(([name, value]) => `| ${name} | ${value.toFixed(1)} |`),
    "",
  ];
  const minutes = reports.map((r): [string, number] => [
    r.group ?? "",
    (Date.parse(r.finishedAt) - Date.parse(r.startedAt)) / 60_000,
  ]);
  return [
    ...table("Group", "Minutes", minutes),
    ...table("Slowest Go tests", "Seconds", times.flatMap(Object.entries)),
  ].join("\n");
}

// Usage: candidate-acceptance-summary.ts <directory>
if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(resolve(process.argv[1])).href
) {
  const dir = process.argv[2];
  const files = await readdir(dir, { recursive: true });
  const read = (prefix: string) =>
    Promise.all(
      files
        .filter((f) => basename(f).startsWith(prefix) && f.endsWith(".json"))
        .map(async (f) => JSON.parse(await readFile(join(dir, f), "utf8"))),
    );
  process.stdout.write(
    summary(await read("acceptance-"), await read("go-times-")),
  );
}
