import test from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from '../src/api.ts';
import { forecastApi, monthPeriodId, type ForecastApi, type ForecastItem, type ForecastRole, type ForecastUser } from '../src/forecasts/forecast-api.ts';
import { ForecastState, forecastRows, periodIds, periodOf, periodRange, shiftPeriod, team } from '../src/forecasts/forecast-state.ts';

const t = (key: string) => key;
const roles: ForecastRole[] = [{ id: 'ceo', parentId: null }, { id: 'vp', parentId: 'ceo' }, { id: 'rep', parentId: 'vp' }, { id: 'other', parentId: 'ceo' }];
const users: ForecastUser[] = [
  { id: 'top', name: 'Top', roleId: 'ceo', active: true }, { id: 'boss', name: 'Boss', roleId: 'vp', active: true }, { id: 'peer', name: 'Peer', roleId: 'vp', active: true },
  { id: 'rep1', name: 'Rep 1', roleId: 'rep', active: true }, { id: 'rep2', name: 'Rep 2', roleId: 'rep', active: true }, { id: 'left', name: 'Left', roleId: 'rep', active: false }, { id: 'side', name: 'Side', roleId: 'other', active: true }, { id: 'none', name: 'None', roleId: null, active: true },
];
const item = (ownerId: string, month: number, category: ForecastItem['category'], amount: number, hasAdjustment = false): ForecastItem =>
  ({ ownerId, periodId: monthPeriodId(2031, month), category, amount, hasAdjustment });
const fakeApi = (over: Partial<ForecastApi>): ForecastApi => ({
  roles: async () => roles, users: async () => users, items: async () => [], quotas: async () => [], adjustments: async () => [], opportunities: async () => [],
  adjust: async () => undefined, changeAdjustment: async () => undefined, removeAdjustment: async () => undefined, ...over,
});
const state = (api: ForecastApi, me = 'boss') => new ForecastState(t, async () => ({ id: me }), async () => 'EUR', api, new Date(2031, 2, 15));

test('periods: ids, ranges and stepping across a year', () => {
  assert.deepEqual(periodIds({ kind: 'Quarter', year: 2031, number: 1 }), ['026000000203101AAA', '026000000203102AAA', '026000000203103AAA']);
  assert.deepEqual(periodRange({ kind: 'Month', year: 2032, number: 2 }), { start: '2032-02-01', end: '2032-02-29' });
  assert.deepEqual(periodRange({ kind: 'Quarter', year: 2031, number: 4 }), { start: '2031-10-01', end: '2031-12-31' });
  assert.deepEqual(shiftPeriod({ kind: 'Month', year: 2031, number: 12 }, 1), { kind: 'Month', year: 2032, number: 1 });
  assert.deepEqual(shiftPeriod({ kind: 'Quarter', year: 2031, number: 1 }, -1), { kind: 'Quarter', year: 2030, number: 4 });
  assert.deepEqual(periodOf('Quarter', new Date(2031, 7, 9)), { kind: 'Quarter', year: 2031, number: 3 });
});

test('the team is the user and everyone in a role below, never peers or other branches', () => {
  assert.deepEqual(team('boss', users, roles).map(m => `${m.depth}:${m.user.id}`), ['0:boss', '1:rep1', '1:rep2', '1:left']);
  assert.deepEqual(team('top', users, roles).map(m => `${m.depth}:${m.user.id}`), ['0:top', '1:boss', '1:peer', '2:rep1', '2:rep2', '2:left', '1:side']);
  assert.deepEqual(team('none', users, roles).map(m => m.user.id), ['none']);
  assert.deepEqual(team('gone', users, roles), []);
});

test('rows add up the months of a quarter and work out attainment', () => {
  const rows = forecastRows(team('boss', users, roles), [
    item('boss', 1, 'ClosedOnly', 100), item('boss', 2, 'ClosedOnly', 50), item('boss', 3, 'CommitOnly', 70, true), item('rep1', 1, 'PipelineOnly', 5), item('side', 1, 'ClosedOnly', 999),
  ], [{ ownerId: 'boss', periodId: monthPeriodId(2031, 1), amount: 200 }, { ownerId: 'boss', periodId: monthPeriodId(2031, 2), amount: 100 }]);
  assert.deepEqual(rows.map(r => [r.user.id, r.quota, r.amounts.ClosedOnly, r.amounts.CommitOnly, r.amounts.PipelineOnly, r.adjusted.CommitOnly, r.attainment]), [
    ['boss', 300, 150, 70, 0, true, 0.5], ['rep1', null, 0, 0, 5, false, null], ['rep2', null, 0, 0, 0, false, null],
  ]);
});

test('the page loads the hierarchy once and the numbers per period', async () => {
  const calls: string[] = [];
  const s = state(fakeApi({
    users: async () => { calls.push('users'); return users; },
    items: async ids => { calls.push(`items ${ids.join(',')}`); return [item('rep1', 3, 'CommitOnly', 200)]; },
    adjustments: async ids => { calls.push(`adjustments ${ids.length}`); return []; },
  }));
  await s.load();
  assert.deepEqual([s.me, s.currency, s.rows.length, s.rows[1]!.amounts.CommitOnly], ['boss', 'EUR', 3, 200]);
  await s.setKind('Quarter');
  assert.deepEqual(s.period, { kind: 'Quarter', year: 2031, number: 1 });
  await s.step(1);
  assert.deepEqual(calls, ['users', 'items 026000000203103AAA', 'adjustments 1', 'items 026000000203101AAA,026000000203102AAA,026000000203103AAA',
    'items 026000000203104AAA,026000000203105AAA,026000000203106AAA']);
  const failed = state(fakeApi({ items: async () => { throw new ApiError(503, 'SERVER_UNAVAILABLE'); } }));
  await failed.load();
  assert.notEqual(failed.error, '');
  assert.equal(failed.loading, false);
});

test('a number opens its opportunities; a manager adjusts the forecasts below, in a month, for Commit and Best Case', async () => {
  const calls: string[] = [];
  let adjustments = [{ id: 'a1', ownerId: 'top', forecastOwnerId: 'rep2', periodId: monthPeriodId(2031, 3), category: 'CommitOnly' as const, amount: 9, note: 'theirs' }];
  const s = state(fakeApi({
    adjustments: async () => adjustments,
    opportunities: async (owners, category, start, end) => { calls.push(`opps ${owners.join(',')} ${category} ${start} ${end}`); return [{ id: 'o1', name: 'Deal', account: 'Acme', owner: 'Rep 1', amount: 200, currency: '', closeDate: '2031-03-31', stage: 'Negotiation' }]; },
    adjust: async (owner, start, category, amount, note) => { calls.push(`adjust ${owner} ${start} ${category} ${amount} ${note}`); adjustments = [...adjustments, { id: 'a2', ownerId: 'boss', forecastOwnerId: owner, periodId: monthPeriodId(2031, 3), category, amount: Number(amount), note }]; },
    changeAdjustment: async (id, amount, note) => { calls.push(`change ${id} ${amount} ${note}`); },
    removeAdjustment: async id => { calls.push(`remove ${id}`); },
  }));
  await s.load();
  const [boss, rep1, rep2] = s.rows;
  await s.open(boss!, 'CommitOnly');
  assert.equal(s.detail!.canAdjust, false, 'not your own forecast');
  assert.equal(s.detail!.opportunities.length, 1);
  await s.open(rep1!, 'PipelineOnly');
  assert.equal(s.detail!.canAdjust, false, 'pipeline is not adjustable');
  await s.open(rep2!, 'CommitOnly');
  assert.deepEqual([s.detail!.canAdjust, s.detail!.adjustment?.id, s.amount], [true, undefined, ''], 'another manager has an independent adjustment');
  await s.open(rep1!, 'CommitOnly');
  assert.equal(s.detail!.canAdjust, true);
  assert.equal(s.dirty, false);
  s.amount = 'lots';
  assert.equal(s.dirty, true, 'an unsaved edit is asked about before the modal closes');
  assert.equal(await s.saveAdjustment(), false);
  assert.equal(s.actionError, 'forecasts.amountInvalid');
  Object.assign(s, { amount: ' 500.50 ', note: ' sure ' });
  assert.equal(await s.saveAdjustment(), true);
  await s.open(s.rows[1]!, 'CommitOnly');
  assert.deepEqual([s.detail!.adjustment?.id, s.amount, s.note], ['a2', '500.5', 'sure']);
  s.amount = '600';
  assert.equal(await s.saveAdjustment(), true);
  assert.equal(await s.removeAdjustment(), true);
  await s.setKind('Quarter');
  await s.open(s.rows[1]!, 'CommitOnly');
  assert.equal(s.detail!.canAdjust, false, 'adjustments are per month');
  assert.deepEqual(calls, ['opps boss,rep1,rep2,left CommitOnly 2031-03-01 2031-03-31', 'opps rep1 PipelineOnly 2031-03-01 2031-03-31', 'opps rep2 CommitOnly 2031-03-01 2031-03-31',
    'opps rep1 CommitOnly 2031-03-01 2031-03-31', 'adjust rep1 2031-03-01 CommitOnly 500.50 sure', 'opps rep1 CommitOnly 2031-03-01 2031-03-31', 'change a2 600 sure', 'remove a2',
    'opps rep1 CommitOnly 2031-01-01 2031-03-31']);
});

test('duplicate adjustments by the same manager are reported and the client writes safe SOQL', async () => {
  const s = state(fakeApi({ adjust: async () => { throw new ApiError(400, 'DUPLICATE_VALUE'); } }));
  await s.load();
  await s.open(s.rows[1]!, 'BestCaseOnly');
  s.amount = '1';
  assert.equal(await s.saveAdjustment(), false);
  assert.equal(s.actionError, 'forecasts.alreadyAdjusted');
  // A single-currency org has no Opportunity.CurrencyIsoCode: the client learns that once.
  Object.defineProperty(globalThis, 'location', { value: { origin: 'https://app.example.invalid' }, configurable: true });
  const seen: string[] = [];
  const api = forecastApi(async path => {
    seen.push(decodeURIComponent(path));
    if (path.includes('CurrencyIsoCode')) throw new ApiError(400, 'INVALID_FIELD');
    if (path.includes('ForecastingItem') && !path.startsWith('query/')) return { records: [{ OwnerId: 'a', PeriodId: 'p', ForecastingItemCategory: 'ClosedOnly', ForecastAmount: 1 }], nextRecordsUrl: '/services/data/v65.0/query/01gNEXT-2000' };
    if (path === 'query/01gNEXT-2000') return { records: [{ OwnerId: 'b', PeriodId: 'p', ForecastingItemCategory: 'ClosedOnly', ForecastAmount: 2 }] };
    return { records: [] };
  });
  await api.opportunities(["005'x", '005B'], 'BestCaseOnly', '2031-03-01', '2031-03-31');
  await api.opportunities(['005B'], 'CommitOnly', '2031-03-01', '2031-03-31');
  const where = " FROM Opportunity WHERE CloseDate >= 2031-03-01 AND CloseDate <= 2031-03-31 AND ForecastCategoryName = 'Best Case' AND OwnerId IN ('005x', '005B') ORDER BY Amount DESC NULLS LAST LIMIT 201";
  assert.deepEqual(seen.slice(0, 2), [`query?q=SELECT Id, Name, Account.Name, Owner.Name, Amount, CurrencyIsoCode, CloseDate, StageName${where}`, `query?q=SELECT Id, Name, Account.Name, Owner.Name, Amount, CloseDate, StageName${where}`]);
  assert.equal(seen.length, 3, 'the second list does not ask for the field again');
  assert.deepEqual((await api.items(['p'])).map(i => i.amount), [1, 2], 'every page of a result is read');
});
