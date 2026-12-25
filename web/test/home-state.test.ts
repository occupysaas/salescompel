import test from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from '../src/api.ts';
import type { CardResult } from '../src/home/home-api.ts';
import { HomeState } from '../src/home/home-state.ts';

const ok = (Id: string): CardResult => ({ state: 'ok', rows: [{ Id }] });
const deals = { object: 'Opportunity', soql: 'DEALS' }, leads = { object: 'Lead', soql: 'LEADS' };
/** Lets pending promises run until a request is out; fails, rather than hangs, when it never is. */
async function sent(done: () => boolean) {
  for (let turn = 0; turn < 1000 && !done(); turn++) await new Promise(resolve => setImmediate(resolve));
  assert.ok(done(), 'the request was not sent');
}
const everything = async () => new Set(['Opportunity', 'Lead']);

test('queries on objects the person cannot open are not sent', async () => {
  const sent: object[] = [];
  const s = new HomeState(async queries => { sent.push(queries); return { deals: ok('1') }; }, async () => new Set(['Opportunity']));
  await s.load({ deals, leads });
  assert.deepEqual(sent, [{ deals: 'DEALS' }]);
  assert.deepEqual(s.cards, { leads: { state: 'hidden' }, deals: ok('1') });
  assert.equal(s.loading, false);
});
test('without the object list every query is sent, and the server decides', async () => {
  const s = new HomeState(async () => ({ deals: ok('1') }), async () => { throw new Error('offline'); });
  await s.load({ deals });
  assert.deepEqual(s.cards, { deals: ok('1') });
});
test('a second load wins over a slower first one', async () => {
  const answers: ((r: Record<string, CardResult>) => void)[] = [];
  const s = new HomeState(() => new Promise(resolve => answers.push(resolve)), everything);
  const first = s.load({ deals }); await sent(() => answers.length === 1);
  const second = s.load({ deals }); await sent(() => answers.length === 2);
  answers[1]!({ deals: ok('new') }); await second;
  answers[0]!({ deals: ok('old') }); await first;
  assert.deepEqual(s.cards.deals, ok('new'));
});
test('nothing changes after cancel', async () => {
  let answer!: (r: Record<string, CardResult>) => void;
  const s = new HomeState(() => new Promise(resolve => { answer = resolve; }), everything);
  const loading = s.load({ deals });
  await sent(() => !!answer);
  s.cancel(); answer({ deals: ok('1') }); await loading;
  assert.deepEqual(s.cards, {});
});
test('retry sends one card again and leaves the others', async () => {
  const sent: object[] = [];
  const s = new HomeState(async queries => { sent.push(queries); return Object.fromEntries(Object.keys(queries).map(k => [k, ok(String(sent.length))])); }, everything);
  await s.load({ deals, leads }); const before = s.cards.leads;
  await s.retry('deals');
  assert.deepEqual(sent, [{ deals: 'DEALS', leads: 'LEADS' }, { deals: 'DEALS' }]);
  assert.deepEqual(s.cards.deals, ok('2')); assert.equal(s.cards.leads, before);
});
test('a retry of one card does not drop the answer to another', async () => {
  const answers: Record<string, (r: Record<string, CardResult>) => void> = {};
  const s = new HomeState(queries => new Promise(resolve => { answers[Object.keys(queries).join()] = resolve; }), everything);
  const loading = s.load({ deals, leads });
  await sent(() => !!answers['deals,leads']);
  answers['deals,leads']!({ deals: { state: 'error', code: 'X' }, leads: { state: 'error', code: 'X' } }); await loading;
  const a = s.retry('deals'), b = s.retry('leads');
  await sent(() => !!answers.leads);
  answers.leads!({ leads: ok('l') }); answers.deals!({ deals: ok('d') }); await Promise.all([a, b]);
  assert.deepEqual(s.cards, { deals: ok('d'), leads: ok('l') });
});
test('when the batch fails, each card it held says so', async () => {
  const s = new HomeState(async () => { throw new ApiError(503, 'SERVER_UNAVAILABLE'); }, everything);
  await s.load({ deals, leads });
  const failed = { state: 'error', code: 'SERVER_UNAVAILABLE' };
  assert.deepEqual(s.cards, { deals: failed, leads: failed });
});
test('a card with a request of its own loads, fails and retries alone', async () => {
  let fail = true;
  const s = new HomeState(async () => ({ deals: ok('1') }), everything);
  await s.load({ deals }, { emails: { load: async () => { if (fail) throw new ApiError(500, 'UNKNOWN'); return [{ id: 'e' }]; } } });
  assert.deepEqual(s.cards, { deals: ok('1'), emails: { state: 'error', code: 'UNKNOWN' } });
  fail = false; await s.retry('emails');
  assert.deepEqual(s.cards.emails, { state: 'ok', rows: [{ id: 'e' }] });
});
test('a page has nothing to show once every card is hidden', async () => {
  const s = new HomeState(async () => ({ deals: { state: 'hidden' } }), async () => new Set(['Opportunity']));
  assert.equal(s.nothing, false);
  await s.load({ deals, leads }); assert.equal(s.nothing, true);
});
test('a card with a request of its own is hidden when none of its objects can be opened', async () => {
  let asked = false;
  const recent = { objects: ['Contact', 'Account'], load: async () => { asked = true; return []; } };
  const s = new HomeState(async () => ({}), async () => new Set(['Lead']));
  await s.load({}, { recent }); assert.deepEqual(s.cards.recent, { state: 'hidden' }); assert.equal(asked, false);
});
test('a query that only helps another card does not count as something to show', async () => {
  const s = new HomeState(async () => ({ deals: { state: 'hidden' }, currency: ok('1') }), everything);
  await s.load({ deals, currency: { object: 'Opportunity', soql: 'C', helper: true } });
  assert.equal(s.nothing, true);
});
test('loading again keeps what is on screen until the answer, unless the question changed', async () => {
  const answers: ((r: Record<string, CardResult>) => void)[] = [];
  const s = new HomeState(() => new Promise(resolve => answers.push(resolve)), everything);
  const first = s.load({ deals }); await sent(() => answers.length === 1); answers[0]!({ deals: ok('1') }); await first;
  const again = s.load({ deals }, {}, true); await sent(() => answers.length === 2);
  assert.deepEqual(s.cards.deals, ok('1')); assert.equal(s.loading, true);
  answers[1]!({ deals: ok('2') }); await again; assert.deepEqual(s.cards.deals, ok('2'));
  void s.load({ deals }); assert.deepEqual(s.cards, {}); s.cancel();
});
