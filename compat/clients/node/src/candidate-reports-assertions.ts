import assert from "node:assert/strict";
export const reportsSteps = [
  "reports/admin",
  "reports/restricted",
  "reports/folders",
  "reports/broken-filter",
];
type Aggregate = { StageName?: string | null; expr0: number; expr1: unknown };
type Total = { count: number; measures: unknown[] };
// Keep decimal strings exact, including values beyond Number's safe range.
function decimal(value: unknown) {
  if (value === null) return null;
  assert.ok(typeof value === "string" || typeof value === "number");
  const raw = String(value);
  assert.match(raw, /^-?\d+(\.\d+)?$/);
  const [whole, fraction = ""] = raw.split(".");
  const digits = BigInt(whole + fraction).toString();
  const scale = fraction.length;
  if (digits === "0") return "0";
  const negative = digits.startsWith("-");
  const padded = digits.replace("-", "").padStart(scale + 1, "0");
  const normalized = scale
    ? `${padded.slice(0, -scale)}.${padded.slice(-scale)}`
        .replace(/0+$/, "")
        .replace(/\.$/, "")
    : padded;
  return (negative ? "-" : "") + normalized;
}
export function assertPipeline(
  result: { groups: (Total & { key: (string | null)[] })[]; total: Total },
  rows: Aggregate[],
  total: Aggregate,
  metric: { status: string; value: unknown },
) {
  const ordered = (items: unknown[][]) =>
    items.sort((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b)));
  assert.deepEqual(
    ordered(
      result.groups.map((g) => [g.key[0], g.count, decimal(g.measures[0])]),
    ),
    ordered(rows.map((r) => [r.StageName, r.expr0, decimal(r.expr1)])),
  );
  assert.equal(result.total.count, total.expr0);
  assert.equal(decimal(result.total.measures[0]), decimal(total.expr1));
  assert.equal(metric.status, "ok");
  assert.equal(decimal(metric.value), decimal(total.expr1));
}
export type CleanupLabel =
  "resources" | "field" | "opportunity-default" | "account-default";
export async function reportsCleanup(
  actions: [CleanupLabel, () => Promise<unknown>][],
  report: (message: string) => void = console.error,
) {
  const errors: unknown[] = [];
  for (const [label, action] of actions) {
    try {
      await action();
    } catch (error) {
      report(`Reports cleanup failed: ${label}`);
      errors.push(error);
    }
  }
  if (errors.length) throw new AggregateError(errors, "Reports cleanup failed");
}

export function resourceDeletes<Owner>(
  owners: ReadonlyMap<string, Owner>,
  remove: (owner: Owner, path: string) => Promise<unknown>,
): [CleanupLabel, () => Promise<unknown>][] {
  return [...owners]
    .reverse()
    .map(([path, owner]) => ["resources", () => remove(owner, path)]);
}

export async function withReportCleanup(
  perform: () => Promise<void>,
  cleanup: () => Promise<void>,
) {
  try {
    await perform();
  } catch (original) {
    try {
      await cleanup();
    } catch (failure) {
      const failures =
        failure instanceof AggregateError ? failure.errors : [failure];
      throw new AggregateError(
        [original, ...failures],
        "Report proof and cleanup failed",
        { cause: original },
      );
    }
    throw original;
  }
  await cleanup();
}
