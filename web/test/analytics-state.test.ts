import test from 'node:test';
import assert from 'node:assert/strict';
import { AnalyticsListState, ReportState } from '../src/analytics/state.ts';

test('list filters reach candidate routes and stale replies cannot replace current results', async () => {
  const requests: string[] = [];
  let finish: (v: unknown) => void = () => {};
  const state = new AnalyticsListState('reports', async (path: string) => {
    requests.push(path);
    if (requests.length === 1) return new Promise(resolve => { finish = resolve; });
    return [{ id: 'current', label: 'Filtered' }];
  });
  const first = state.load();
  state.folder = 'Public'; state.query = 'A & B'; await state.load();
  finish([{ id: 'stale' }]); await first;
  assert.equal(requests[1], 'candidate/reports?folder=Public&q=A+%26+B');
  assert.equal(state.rows[0]?.id, 'current');
  assert.equal(state.loading, false);
});

test('failed list requests clear results and expose safe errors only', async () => {
  const state = new AnalyticsListState('dashboards', async () => { throw new Error('private data'); });
  await state.load();
  assert.equal(state.error, 'REQUEST_FAILED'); assert.deepEqual(state.rows, []);
});

test('report run loads its definition and field labels, posts the saved run, and discards previous results', async () => {
  const calls: string[] = [];
  const request = async (path: string, method = 'GET') => {
    calls.push(`${method} ${path}`);
    if (path.endsWith('/run')) return { total: { count: 0, measures: [] } };
    if (path.includes('/fields?')) return [{ path: 'Amount', type: 'currency', label: 'Amount' }];
    return { id: '00O/1', label: 'Report', canEdit: false, definition: { object: 'Opportunity' } };
  };
  const state = new ReportState(request, async () => 'EUR');
  await state.load('00O/1');
  assert.ok(calls.includes('POST candidate/reports/00O%2F1/run'));
  assert.ok(calls.includes('GET candidate/reports/fields?object=Opportunity'));
  assert.equal(state.currency, 'EUR'); assert.equal(state.fields[0]?.type, 'currency');
  assert.equal(state.result?.total.count, 0);
});

test('currency lookup failure keeps a permitted report usable with the record-page USD fallback', async () => {
  const state = new ReportState(async path => path.endsWith('/run') ? { total: { count: 1, measures: [] } }
    : path.includes('/fields?') ? [] : { definition: { object: 'Account' } }, async () => { throw new Error('currency lookup denied'); });
  await state.load('report');
  assert.equal(state.error, ''); assert.equal(state.result?.total.count, 1); assert.equal(state.currency, 'USD');
});

test('late saved report responses cannot replace a new route and failed reruns clear old data', async () => {
  let finish: (v: unknown) => void = () => {};
  let fail = false;
  const state = new ReportState(async path => {
    if (fail) throw new Error('private query data');
    if (path === 'candidate/reports/old') return new Promise(resolve => { finish = resolve; });
    return path.endsWith('/run') ? { total: { count: 2, measures: [] } } : path.includes('/fields?') ? [] : { id: 'new', definition: { object: 'Account' } };
  }, async () => 'USD');
  const old = state.load('old'); await state.load('new');
  finish({ id: 'old', definition: { object: 'Account' } }); await old;
  assert.equal(state.report?.id, 'new');
  fail = true; await state.load('new');
  assert.equal(state.result, null); assert.equal(state.report, null); assert.equal(state.error, 'REQUEST_FAILED');
});
