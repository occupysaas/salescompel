import test from 'node:test';
import assert from 'node:assert/strict';
import { shares, isEmpty } from '../src/home/chart-layout.ts';
const points = (...values: number[]) => values.map((value, i) => ({ label: `L${i}`, value }));

test('bars are in proportion to the largest one', () => {
  assert.deepEqual(shares(points(50, 200, 0)), [25, 100, 0]);
});
test('all zero is flat, not NaN, and a negative value has no length', () => {
  assert.deepEqual(shares(points(0, 0)), [0, 0]);
  assert.deepEqual(shares(points(-5, 10)), [0, 100]);
  assert.deepEqual(shares(points(-5, -10)), [0, 0]);
  assert.deepEqual(shares([]), []);
});
test('a chart is empty when nothing was counted, not when the sums are zero', () => {
  assert.equal(isEmpty(points(0, 0)), true);
  assert.equal(isEmpty([]), true);
  assert.equal(isEmpty(points(-5, 0)), false);
  assert.equal(isEmpty([{ label: 'Prospecting', value: 0, count: 2 }]), false);
});
