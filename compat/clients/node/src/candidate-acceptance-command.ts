import { readSelection } from "./candidate-acceptance-selection.ts";
import { parseArgs } from "node:util";
import { mkdtemp, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import {
  runAcceptance,
  withAcceptanceSignals,
} from "./candidate-acceptance-run.ts";
import { validateOutputDestination } from "./candidate-acceptance-preflight.ts";
import {
  groupIDs,
  acceptanceGroups,
  validateGroups,
  type GroupID,
} from "./candidate-acceptance-groups.ts";
import type { Scope } from "./candidate-acceptance-contract.ts";
import { publishAcceptanceReport } from "./candidate-acceptance-contract.ts";
import {
  combineGroupReports,
  CombineRejection,
} from "./candidate-acceptance-combine.ts";
const say = (s: string) => process.stdout.write(s + "\n");
export async function candidateAcceptanceMain(
  argv: string[],
  env: NodeJS.ProcessEnv,
): Promise<0 | 1 | 2> {
  return executeCandidateAcceptance(argv, env);
}
async function executeCandidateAcceptance(
  argv: string[],
  env: NodeJS.ProcessEnv,
  discovery: () => void = () => {},
): Promise<0 | 1 | 2> {
  let args;
  try {
    args = parseArgs({
      args: argv,
      allowPositionals: true,
      options: {
        out: { type: "string" },
        port: { type: "string" },
        group: { type: "string" },
        list: { type: "boolean" },
        json: { type: "boolean" },
      },
    });
    if (args.positionals[0] === "combine") {
      if (
        !args.values.out ||
        args.values.port ||
        args.values.group ||
        args.values.list ||
        args.values.json
      )
        return 2;
      try {
        await validateOutputDestination(args.values.out);
        const reports = await Promise.all(
          args.positionals
            .slice(1)
            .map(async (file) => JSON.parse(await readFile(file, "utf8"))),
        );
        const report = combineGroupReports(reports);
        await publishAcceptanceReport(args.values.out, report);
        return report.outcome === "passed"
          ? 0
          : report.outcome === "failed"
            ? 1
            : 2;
      } catch (error) {
        const category =
          error instanceof CombineRejection ? error.message : "RESULT";
        const reason =
          error instanceof CombineRejection
            ? error.reason
            : "report input or output invalid";
        process.stderr.write(`combine: ${category}: ${reason}\n`);
        return 2;
      }
    }
    if (args.values.list || args.values.json) {
      if (
        args.positionals.length ||
        args.values.out ||
        args.values.port ||
        args.values.group ||
        (args.values.list && args.values.json)
      )
        return 1;
      discovery();
      validateGroups();
      say(
        args.values.json
          ? JSON.stringify(groupIDs)
          : groupIDs
              .map((g) => `${g}: ${acceptanceGroups[g].join(" ")}`)
              .join("\n"),
      );
      return 0;
    }
    if (args.values.group) {
      if (args.positionals.length) return 1;
      args.positionals = ["group", args.values.group];
    }
    const [scope, group] = args.positionals;
    if (scope === "group") {
      if (
        args.positionals.length !== 2 ||
        !groupIDs.includes(group as GroupID) ||
        !args.values.out
      )
        return 1;
      validateGroups();
    } else if (
      args.positionals.length !== 1 ||
      !["full", "candidate-only"].includes(scope) ||
      (scope === "full" && !args.values.out)
    )
      return 1;
  } catch {
    return argv[0] === "combine" ? 2 : 1;
  }
  const scope = args.positionals[0] as Scope;
  const group =
    scope === "group" ? (args.positionals[1] as GroupID) : undefined;
  const out =
    args.values.out ??
    join(
      await mkdtemp(join(tmpdir(), "salescompel-candidate-summary-")),
      "summary.json",
    );
  try {
    await validateOutputDestination(out);
    if (!args.values.out) say(`Candidate-only summary: ${out}`);
    return await withAcceptanceSignals(async (signals) => {
      const report = await runAcceptance(
        {
          scope,
          ...(group ? { group } : {}),
          out: resolve(out),
          ...(args.values.port ? { port: Number(args.values.port) } : {}),
        },
        env,
        signals,
      );
      await publishAcceptanceReport(out, report, readSelection(env));
      return report.outcome === "passed"
        ? 0
        : report.outcome === "failed"
          ? 1
          : 2;
    });
  } catch (error) {
    // Category only: messages may carry private diagnostics.
    const code = error instanceof Error ? error.message : "";
    process.stderr.write(
      `candidate acceptance: ${/^[A-Z][A-Z_]{1,40}$/.test(code) ? code : "unexpected error"}\n`,
    );
    return 2;
  }
}
if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(resolve(process.argv[1])).href
) {
  let discovery = false;
  process.exitCode = await executeCandidateAcceptance(
    process.argv.slice(2),
    process.env,
    () => {
      discovery = true;
    },
  );
  if (!discovery)
    say(
      `Candidate acceptance ${process.exitCode === 0 ? "passed" : process.exitCode === 1 ? "failed" : "blocked"}; no Salesforce compatibility certification.`,
    );
}
