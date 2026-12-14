// Plan 48 acceptance: the step ids, and the check that the default throttles
// never refused a client of the run. Kept apart from candidate-limits.ts
// because the acceptance contract needs the ids while it is still loading.
import { readFile } from "node:fs/promises";
import type { CandidateOutput } from "./candidate-acceptance-service.ts";

/** Steps of the oauth gate, in run order. */
export const limitSteps = [
  "limits/daily-allowance-jsforce",
  "limits/auth-throttle",
  "limits/user-throttle",
];
/** Checked in the cleanup gate, after the last candidate process stopped. */
export const DEFAULTS_STEP = "limits/defaults-do-not-trip";

/**
 * The run's own sign-in budget. Every client of the run signs in from
 * 127.0.0.1, so with the default burst of 100 a fast runner could be refused
 * by the address throttle. The budget gives the run a burst it cannot use
 * up; the rate and the user throttle keep their defaults, and
 * limits/auth-throttle shows the address refusal itself.
 */
export const RUN_SIGN_IN_BUDGET = "--auth-burst=10000";

/**
 * The flags of one `serve` process of the run: the run's budget first, so
 * that a step's own flags, which come later, win (the last value of a flag
 * counts).
 */
export const serveFlags = (flags: readonly string[]): string[] => [
  RUN_SIGN_IN_BUDGET,
  ...flags,
];

/** The `throttle: <kind>` lines of the processes that ran with the defaults. */
export async function throttleLines(
  outputs: readonly CandidateOutput[],
): Promise<string[]> {
  const lines: string[] = [];
  for (const [i, output] of outputs.entries()) {
    if (output.throttled) continue;
    for (const path of output.paths)
      for (const line of (await readFile(path, "utf8")).split("\n")) {
        const at = line.indexOf("throttle:");
        if (at >= 0)
          lines.push(`candidate process ${i + 1}: ${line.slice(at)}`);
      }
  }
  return lines;
}

/**
 * Returns the step id when no default throttle refused anything, else nothing
 * and the reason on stderr. A run that started its server fails when no
 * process ran with the defaults, so an empty list never passes for it. A run
 * that stopped before that has failed or is blocked for its own reason.
 */
export async function defaultsStep(
  outputs: readonly CandidateOutput[],
  serverStarted: boolean,
): Promise<string[]> {
  let problems: string[];
  try {
    problems = await throttleLines(outputs);
    if (serverStarted && outputs.every((o) => o.throttled))
      problems.push("no candidate process ran with the default throttles");
  } catch {
    problems = ["a candidate output file could not be read"];
  }
  for (const problem of problems)
    process.stderr.write(`Limits ${DEFAULTS_STEP}: ${problem}\n`);
  return problems.length ? [] : [DEFAULTS_STEP];
}
