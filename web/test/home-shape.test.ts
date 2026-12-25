import test from 'node:test';
import assert from 'node:assert/strict';
import { RawNumber } from '../src/records/fields.ts';
import { byStage, figure, allOk, lastMonths, lastWeeks, topSources, unlessHidden } from '../src/home/home-shape.ts';

test('a figure over no records is zero', () => {
  assert.deepEqual(figure([{ n: 0, total: null }]), { value: 0, count: 0 });
  assert.deepEqual(figure([]), { value: 0, count: 0 });
  assert.deepEqual(figure([{ n: 3, total: 12.5 }]), { value: 12.5, count: 3 });
  assert.deepEqual(figure([{ n: 1, total: new RawNumber('12345678901234567.89') }]).value, 12345678901234567.89);
});
test('months run up to this one and missing ones are zero', () => {
  const points = lastMonths([{ y: 2026, m: 2, total: 5 }, { y: 2025, m: 12, total: 7 }], '2026-02-10', 6);
  assert.deepEqual(points.map(p => p.label), ['2025-09', '2025-10', '2025-11', '2025-12', '2026-01', '2026-02']);
  assert.deepEqual(points.map(p => p.value), [0, 0, 0, 7, 0, 5]);
});
test('a month of deals without an amount still counts them', () => {
  assert.deepEqual(lastMonths([{ y: 2026, m: 2, total: null, n: 3 }], '2026-02-10', 1), [{ label: '2026-02', value: 0, count: 3 }]);
});
test('weeks start on Sunday, the newest last', () => {
  const counts = [8, 7, 6, 5, 4, 3, 2, 1];
  const on = (today: string) => lastWeeks(counts, today);
  assert.deepEqual(on('2026-12-27').map(p => p.label).slice(-2), ['2026-12-20', '2026-12-27']); // a Sunday
  assert.deepEqual(on('2026-12-26').map(p => p.label).slice(-2), ['2026-12-13', '2026-12-20']); // a Saturday
  assert.deepEqual(on('2026-12-26').map(p => p.value), [1, 2, 3, 4, 5, 6, 7, 8]);
});
test('more than seven sources end in Other', () => {
  const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ LeadSource: `S${i}`, n: i + 1 }));
  assert.deepEqual(topSources(rows(9), 7).map(p => [p.label, p.value, p.kind]), [
    ['S8', 9, undefined], ['S7', 8, undefined], ['S6', 7, undefined], ['S5', 6, undefined], ['S4', 5, undefined], ['S3', 4, undefined], ['', 6, 'other']]);
  assert.equal(topSources(rows(7), 7).length, 7);
  assert.equal(topSources(rows(7), 7).some(p => p.kind), false);
});
test('leads without a source count together as None', () => {
  assert.deepEqual(topSources([{ LeadSource: null, n: 2 }, { LeadSource: '', n: 1 }, { LeadSource: 'other', n: 1 }], 7),
    [{ label: '', value: 3, kind: 'none' }, { label: 'other', value: 1 }]);
});
test('stages keep the order of the sales process', () => {
  const rows = [{ StageName: 'Old', n: 1, total: 1 }, { StageName: 'Proposal', n: 2, total: 20 }, { StageName: 'Prospecting', n: 3, total: null }];
  assert.deepEqual(byStage(rows, ['Prospecting', 'Qualification', 'Proposal']),
    [{ label: 'Prospecting', value: 0, count: 3 }, { label: 'Proposal', value: 20, count: 2 }, { label: 'Old', value: 1, count: 1 }]);
});
test('a second way of asking counts only when the first is not available', () => {
  const ok = { state: 'ok', rows: [] } as const, hidden = { state: 'hidden' } as const, error = { state: 'error', code: 'X' } as const;
  assert.equal(unlessHidden(hidden, ok), ok); assert.equal(unlessHidden(ok, error), ok); assert.equal(unlessHidden(hidden, hidden), hidden);
  assert.equal(unlessHidden(error, ok), error); assert.equal(unlessHidden(undefined, ok), undefined);
});
test('a card made of several results needs them all', () => {
  const ok = { state: 'ok', rows: [{ n: 1 }] } as const, hidden = { state: 'hidden' } as const, error = { state: 'error', code: 'X' } as const;
  assert.equal(allOk(ok, undefined), undefined); assert.equal(allOk(ok, error), error); assert.equal(allOk(ok, ok), ok);
  assert.equal(allOk(hidden, error), hidden, 'without access the rest does not matter');
  assert.equal(allOk(ok, hidden), ok, 'an extra the person cannot read is left out');
});
