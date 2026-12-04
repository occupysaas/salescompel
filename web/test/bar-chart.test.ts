import test from 'node:test';
import assert from 'node:assert/strict';
import { barLayout } from '../src/analytics/dashboard-state.ts';
test('bars use a shared zero axis with proportional positive and negative values', () => {
  const chart = barLayout([{ label: 'a', value: '-5' }, { label: 'b', value: '10' }]);
  assert.ok(Math.abs(chart.axis - 100 / 3) < 1e-12);
  assert.ok(Math.abs(chart.bars[1]!.width / chart.bars[0]!.width - 2) < 1e-12);
  assert.equal(chart.bars[0]!.x, 0);
  assert.equal(chart.bars[1]!.x, chart.axis);
});
test('all-zero and null bars have finite zero widths; RTL mirrors geometry', () => {
  assert.ok(barLayout([{ label: 'zero', value: '0' }, { label: 'null', value: null }]).bars.every(b => b.width === 0 && Number.isFinite(b.x)));
  const rows = [{ label: 'a', value: '-2' }, { label: 'b', value: '8' }];
  const ltr = barLayout(rows), rtl = barLayout(rows, true);
  assert.equal(rtl.axis, 100 - ltr.axis);
  ltr.bars.forEach((b, i) => { assert.equal(rtl.bars[i]!.x, 100 - b.x - b.width); assert.equal(rtl.bars[i]!.width, b.width); });
});

test('very small decimal magnitudes keep proportional lengths', () => {
  const tiny = '0.' + '0'.repeat(330);
  const chart = barLayout([{ label: 'a', value: tiny + '1' }, { label: 'b', value: tiny + '2' }]);
  assert.equal(chart.bars[1]!.width, 100); assert.equal(chart.bars[0]!.width, 50);
});
