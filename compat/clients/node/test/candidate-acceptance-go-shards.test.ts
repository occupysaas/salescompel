import test from "node:test";
import assert from "node:assert/strict";
import {
  binOf,
  binsOf,
  goTimes,
  isGoGate,
  packagesFor,
  planBins,
} from "../src/candidate-acceptance-go-shards.ts";

const key = (pkg: string, name: string) => `${pkg} ${name}`;
// One large package of 2,000 tests and 50 small ones of 20 tests each.
const sample: Record<string, number> = {};
for (let i = 0; i < 2000; i++) sample[key("big", `TestBig${i}`)] = (i % 9) + 1;
for (let p = 0; p < 50; p++)
  for (let i = 0; i < 20; i++) sample[key(`small${p}`, `TestS${p}x${i}`)] = 1;
const split = (k: string) => k.split(" ") as [string, string];
const loads = (times: Record<string, number>, shards: number) => {
  const plan = planBins(times, shards);
  const out = Array<number>(plan.bins).fill(0);
  for (const [k, seconds] of Object.entries(times))
    out[binOf(plan, ...split(k))] += seconds;
  return out;
};

test("every test gets one bin, whatever order the times come in", () => {
  const plan = planBins(sample, 3);
  const reversed = planBins(
    Object.fromEntries(Object.entries(sample).reverse()),
    3,
  );
  assert.equal(plan.bins, 6);
  for (const k of Object.keys(sample)) {
    const bin = binOf(plan, ...split(k));
    assert.ok(Number.isInteger(bin) && bin >= 0 && bin < 6, k);
    assert.equal(binOf(reversed, ...split(k)), bin, k);
  }
});

test("bins carry nearly equal weight", () => {
  const sums = loads(sample, 3);
  assert.ok(Math.max(...sums) <= Math.min(...sums) * 1.02, sums.join(" "));
});

test("the checked-in times fill their bins evenly", () => {
  const sums = loads(goTimes.tests, goTimes.shards);
  assert.ok(Math.max(...sums) <= Math.min(...sums) * 1.1, sums.join(" "));
});

test("a small package stays whole and a large one is split", () => {
  const plan = planBins(sample, 3);
  const all = ["big", ...Array.from({ length: 50 }, (_, p) => `small${p}`)];
  const lists = Array.from({ length: 6 }, (_, b) => packagesFor(plan, b, all));
  assert.ok(lists.every((l) => l.includes("big")));
  for (const pkg of all.slice(1))
    assert.equal(lists.filter((l) => l.includes(pkg)).length, 1, pkg);
});

test("a test or package missing from the times runs in exactly one bin", () => {
  const plan = planBins(sample, 3);
  const all = ["big", "small7", "brandnew"];
  for (const [pkg, name] of [
    ["big", "TestAddedToday"],
    ["small7", "TestAddedToday"],
    ["brandnew", "TestFirst"],
  ]) {
    const bin = binOf(plan, pkg, name);
    assert.ok(bin >= 0 && bin < 6);
    assert.ok(packagesFor(plan, bin, all).includes(pkg), pkg);
  }
  assert.equal(
    binOf(plan, "small7", "TestAddedToday"),
    binOf(plan, "small7", "TestS7x0"),
  );
  // Every test of an unlisted package shares its one bin.
  assert.equal(
    binOf(plan, "brandnew", "TestFirst"),
    binOf(plan, "brandnew", "TestSecond"),
  );
});

test("only selected packages carry weight", () => {
  const few = ["small1", "small2", "small3", "small4"];
  const plan = planBins(sample, 1, few);
  const bins = few.map((pkg) => binOf(plan, pkg, "TestX"));
  assert.deepEqual([...bins].sort(), [0, 0, 1, 1]);
});

test("each Go gate owns two bins", () => {
  assert.deepEqual(binsOf("go-1"), [0, 1]);
  assert.deepEqual(binsOf("go-3"), [4, 5]);
  assert.ok(isGoGate("go-1"));
  assert.ok(!isGoGate(`go-${goTimes.shards + 1}`));
  assert.ok(!isGoGate("lab"));
  assert.ok(!isGoGate(undefined));
});
