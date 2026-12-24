// The Go suite is split over the groups go-1 to go-N. Each runs two bins at
// once, each with its own database. ci/go-test-times.json gives the tests'
// weights and N (scripts/ci-refresh-test-times.sh). The assignment depends
// only on that file, so every job and the combine step agree on it, and a
// test the file doesn't list still belongs to exactly one bin.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { LANES, type GoTimes } from "./candidate-acceptance-go-times.ts";
import { ROOT } from "./versions.ts";

export const goTimes: GoTimes = JSON.parse(
  readFileSync(join(ROOT, "ci/go-test-times.json"), "utf8"),
);

export type GoGate = `go-${number}`;
export const goGates: readonly GoGate[] = Array.from(
  { length: goTimes.shards },
  (_, i) => `go-${i + 1}` as const,
);
export const isGoGate = (id: string | undefined): id is GoGate =>
  goGates.some((g) => g === id);
export function binsOf(gate: GoGate): [number, number] {
  const first = (Number(gate.slice(3)) - 1) * LANES;
  return [first, first + 1];
}

// A package this small stays in one bin, so only one job links its tests.
const WHOLE_PACKAGE_SECONDS = 360;

export interface Plan {
  bins: number;
  packageBin: Map<string, number>;
  /** Packages whose tests are spread over the bins. */
  split: Set<string>;
  testBin: Map<string, number>;
}

export function planBins(
  times: Record<string, number>,
  shards: number,
  packages?: string[],
): Plan {
  const chosen = packages && new Set(packages);
  const byPackage = new Map<string, [string, number][]>();
  for (const [key, seconds] of Object.entries(times)) {
    const pkg = key.slice(0, key.indexOf(" "));
    if (chosen && !chosen.has(pkg)) continue;
    const tests = byPackage.get(pkg) ?? [];
    tests.push([key, seconds]);
    byPackage.set(pkg, tests);
  }
  const plan: Plan = {
    bins: shards * LANES,
    packageBin: new Map(),
    split: new Set(),
    testBin: new Map(),
  };
  const items: { name: string; seconds: number; to: Map<string, number> }[] =
    [];
  for (const [pkg, tests] of byPackage) {
    const seconds = tests.reduce((sum, [, s]) => sum + s, 0);
    if (seconds <= WHOLE_PACKAGE_SECONDS) {
      items.push({ name: pkg, seconds, to: plan.packageBin });
      continue;
    }
    plan.split.add(pkg);
    for (const [name, s] of tests)
      items.push({ name, seconds: s, to: plan.testBin });
  }
  items.sort(
    (a, b) =>
      b.seconds - a.seconds || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0),
  );
  const load = Array<number>(plan.bins).fill(0);
  for (const item of items) {
    const bin = load.indexOf(Math.min(...load));
    load[bin] += item.seconds;
    item.to.set(item.name, bin);
  }
  return plan;
}

// FNV-1a, 32 bits.
function hash(text: string): number {
  let h = 0x811c9dc5;
  for (const b of Buffer.from(text)) h = Math.imul(h ^ b, 0x01000193) >>> 0;
  return h;
}

export function binOf(plan: Plan, pkg: string, test: string): number {
  if (!plan.split.has(pkg))
    return plan.packageBin.get(pkg) ?? hash(pkg) % plan.bins;
  const key = `${pkg} ${test}`;
  return plan.testBin.get(key) ?? hash(key) % plan.bins;
}

/** The packages of all that may hold tests of bin. */
export const packagesFor = (plan: Plan, bin: number, all: string[]) =>
  all.filter((pkg) => plan.split.has(pkg) || binOf(plan, pkg, "") === bin);
