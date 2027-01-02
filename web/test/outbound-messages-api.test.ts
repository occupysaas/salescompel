// Setup → Outbound messages without a renderer: the client's addresses and bodies, the wording, the state of the two
// tables, the routes and the catalogs. The mounted pages are in outbound-messages.test.ts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ApiError } from '../src/api.ts';
import { bootstrap, endSession } from '../src/session.ts';
import { appRoutes } from '../src/app/routes.ts';
import { fallbackLayers, isModal, type RouteLike } from '../src/app/modal-layers.ts';
import { isCurrentNavigation, navigation, type NavItem } from '../src/app/navigation.ts';
import { outboundMessagesApi, type OutboundDeliveryPage, type OutboundMessagesApi } from '../src/setup/outbound-messages-api.ts';
import {
  ERROR_CODES, OutboundDeliveriesState, OutboundListState, deliveryFailure, errorText, messageFailure, outboundFailure, sentFields, switchChoice, waitingText,
  wsdlFailure, wsdlFile,
} from '../src/setup/outbound-messages.ts';
import { delivery, endpoint, id, message, page } from './support/outbound-messages-mount.ts';

const read = (path: string) => readFile(new URL(path, import.meta.url), 'utf8');
const catalog = async (code: string): Promise<Record<string, string>> => JSON.parse(await read(`../../locales/messages/${code}.json`));
const codes = ['en_US', 'de', 'fr', 'pt_BR', 'iw'];
const t = (key: string, values?: Record<string, string | number>) => values ? `${key} ${JSON.stringify(values)}` : key;
const fake = (over: Partial<OutboundMessagesApi>): OutboundMessagesApi => ({ ...outboundMessagesApi(async () => { throw new Error('not expected'); }), ...over });
const rows = (ids: string[], next = ''): OutboundDeliveryPage => ({ items: ids.map(name => delivery(name)), next });
const ids = (state: OutboundDeliveriesState) => state.items.map(d => d.id);
const later = <T>() => { let resolve!: (value: T) => void; const promise = new Promise<T>(r => { resolve = r; }); return { promise, resolve }; };

test('the client sends each call to its address, with ids and the cursor encoded', async () => {
  const seen: unknown[] = [], blobs: string[] = [];
  const api = outboundMessagesApi(async (path, method = 'GET', data) => { seen.push([method, path, data]); return { items: [message()], next: '' }; },
    async path => { blobs.push(path); return new Blob(['x']); });
  assert.deepEqual((await api.list()).map(m => m.id), [id], 'the list without its envelope');
  await api.get('a/b'); await api.setSending('a/b', true); await api.setSending('c', false);
  await api.deliveries('waiting'); await api.deliveries('failed', 'x+1=');
  await api.retry('d/e'); await api.remove('d/e'); await api.wsdl('a/b');
  assert.deepEqual(seen, [
    ['GET', 'candidate/outboundMessages', undefined],
    ['GET', 'candidate/outboundMessages/a%2Fb', undefined],
    ['PATCH', 'candidate/outboundMessages/a%2Fb', { sending: true }],
    ['PATCH', 'candidate/outboundMessages/c', { sending: false }],
    ['GET', 'candidate/outboundDeliveries?state=waiting', undefined],
    ['GET', 'candidate/outboundDeliveries?state=failed&before=x%2B1%3D', undefined],
    ['POST', 'candidate/outboundDeliveries/d%2Fe/retry', undefined],
    ['DELETE', 'candidate/outboundDeliveries/d%2Fe', undefined],
  ]);
  assert.deepEqual(blobs, ['candidate/outboundMessages/a%2Fb/wsdl']);
});

test('every error code the server can store has its own text, an unknown one a general text with the code', async () => {
  const spec = await read('../../api/candidate-openapi.yaml');
  const schema = spec.slice(spec.indexOf('\n    CandidateOutboundDelivery:'));
  const stored = /lastError:\s+type: string\s+enum: \[([^\]]*)\]/.exec(schema)![1]!.split(',').map(v => v.trim().replace(/^"|"$/g, ''));
  assert.deepEqual(stored, ['', ...ERROR_CODES]);
  const english = await catalog('en_US');
  const text = (lastError: string, state: 'pending' | 'failed' = 'failed') => errorText({ state, lastError }, (key, values = {}) =>
    english[key]!.replace(/\{(\w+)\}/g, (_, name: string) => String(values[name])));
  const texts = ERROR_CODES.map(code => text(code));
  assert.equal(new Set(texts).size, ERROR_CODES.length, texts.join());
  for (const shown of texts) assert.doesNotMatch(shown, /with the code/);
  assert.equal(text('new-code'), 'The attempt failed with the code new-code');
  assert.equal(text(''), 'Expired without an attempt that got an error, for example while its message was off');
  assert.equal(text('', 'pending'), '', 'a waiting delivery without an error has none to show');
  assert.equal(text('timeout', 'pending'), text('timeout'));
});

test('a refusal shows in our words: no access, being sent, gone, no WSDL', () => {
  // Our words win over a message of the server's own, which is English.
  const e = (status: number) => Object.assign(new ApiError(status, 'X'), { message: 'Not found' });
  assert.deepEqual([403, 404].map(status => messageFailure(e(status), t)), ['setup.outbound.noAccess', 'setup.outbound.messageGone']);
  assert.equal(outboundFailure(e(403), t), 'setup.outbound.noAccess');
  assert.deepEqual([403, 404, 409].map(status => deliveryFailure(e(status), t)), ['setup.outbound.noAccess', 'setup.outbound.deliveryGone', 'setup.outbound.beingSent']);
  assert.deepEqual([409, 403, 404].map(status => wsdlFailure(e(status), t)), ['setup.outbound.noWsdl', 'setup.outbound.noAccess', 'setup.outbound.messageGone']);
});

test('a message of the server never reaches the page: it could hold the endpoint, and a token in it', async ctx => {
  ctx.mock.method(globalThis, 'fetch', async (path: string) => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: {} })
    : Response.json([{ errorCode: 'REQUEST_FAILED', message: `No answer from ${endpoint}` }], { status: 500 }));
  ctx.after(() => endSession());
  await bootstrap();
  const api = outboundMessagesApi();
  const calls = [api.list(), api.get(id), api.setSending(id, true), api.deliveries('failed'), api.retry('a'), api.remove('a'), api.wsdl(id)];
  for (const call of calls) {
    const e = await call.then(() => undefined, (refused: unknown) => refused);
    assert.ok(e instanceof ApiError && e.status === 500, String(e));
    for (const text of [e.message, messageFailure(e, t), deliveryFailure(e, t), wsdlFailure(e, t)]) assert.doesNotMatch(text, /listener|token/);
  }
});

test('Id is always among the fields, once; the count takes its plural form; the file has the server’s name', () => {
  assert.deepEqual([sentFields([]), sentFields(['Name', 'ID', 'Phone'])], [['Id'], ['Id', 'Name', 'Phone']]);
  assert.deepEqual([1, 2, 5].map(n => waitingText(n, t, 'en-US')), ['setup.outbound.waitingOn.one {"count":1}', 'setup.outbound.waitingOn.other {"count":2}', 'setup.outbound.waitingOn.other {"count":5}']);
  assert.equal(waitingText(2, t, 'he-IL'), 'setup.outbound.waitingOn.two {"count":2}');
  assert.deepEqual([wsdlFile('Notify_1'), wsdlFile('a/b')], ['Notify_1.wsdl', 'outbound_message.wsdl']);
});

test('a switch goes back to the stored state until the server has changed it', () => {
  const choose = (wanted: boolean, stored: boolean) => { const box = { checked: wanted }; return [switchChoice({ target: box } as never, stored), box.checked]; };
  assert.deepEqual([choose(true, false), choose(false, true), choose(true, true)], [['on', false], ['off', true], ['', true]]);
});

test('a switch that answers while the list loads reloads the list, which may be older', async () => {
  const first = later<ReturnType<typeof message>[]>();
  let calls = 0;
  const state = new OutboundListState(t, fake({ list: () => ++calls === 1 ? first.promise : Promise.resolve([message({ sending: true })]) }));
  const loading = state.load();
  state.changed(message({ sending: true }));
  first.resolve([message()]); await loading; await new Promise(r => setImmediate(r));
  assert.deepEqual([calls, state.rows.map(r => r.sending), state.loading], [2, [true], false]);
});

test('a refresh of the messages keeps the rows meanwhile; a failed one leaves no old rows', async () => {
  const second = later<ReturnType<typeof message>[]>();
  let calls = 0;
  const state = new OutboundListState(t, fake({ list: () => { calls++; if (calls === 3) throw new ApiError(403, 'X'); return calls === 1 ? Promise.resolve([message()]) : second.promise; } }));
  await state.load();
  const refreshing = state.load(true);
  assert.deepEqual([state.rows.length, state.loading], [1, true]);
  second.resolve([message(), message({ id: 'b' })]); await refreshing;
  assert.deepEqual([state.rows.length, state.loading], [2, false]);
  await state.load(true);
  assert.deepEqual([state.rows, state.error, state.loading], [[], 'setup.outbound.noAccess', false]);
});

test('deliveries page by the cursor; a refresh keeps the rows and reloads as many', async () => {
  const asked: string[] = [];
  const pages: Record<string, OutboundDeliveryPage> = { '': rows(['a', 'b'], '1'), 1: rows(['c', 'd'], '2'), 2: rows(['e'], '') };
  const state = new OutboundDeliveriesState(t, fake({ deliveries: async (view, before = '') => { asked.push(`${view} ${before}`); return pages[before]!; } }));
  await state.load();
  assert.deepEqual([ids(state), state.next], [['a', 'b'], '1']);
  await state.more();
  assert.deepEqual([ids(state), state.next], [['a', 'b', 'c', 'd'], '2']);
  asked.length = 0;
  const refreshing = state.load(undefined, true);
  assert.deepEqual([ids(state), state.loading], [['a', 'b', 'c', 'd'], true]);
  await refreshing;
  assert.deepEqual([ids(state), state.next, asked], [['a', 'b', 'c', 'd'], '2', ['waiting ', 'waiting 1']]);
  await state.more(); await state.more();
  assert.deepEqual([ids(state).at(-1), state.next, asked.length], ['e', '', 3], 'nothing follows the last page');
});

test('a page of the other view that comes late is ignored; a failed load leaves no old rows', async () => {
  const slow = later<OutboundDeliveryPage>();
  let fail = false;
  const state = new OutboundDeliveriesState(t, fake({ deliveries: async view => { if (fail) throw new ApiError(403, 'X'); return view === 'waiting' ? slow.promise : rows(['f'], 'n'); } }));
  const old = state.load('waiting');
  await state.load('failed');
  slow.resolve(rows(['w'])); await old;
  assert.deepEqual([state.view, ids(state), state.loading], ['failed', ['f'], false]);
  fail = true; await state.more();
  assert.deepEqual([ids(state), state.next, state.error], [[], '', 'setup.outbound.noAccess']);
});

test('the messages are a page with a menu entry, and a message is a full-page detail over it', async () => {
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ outboundMessages: { name: 'Page' }, outboundMessageDetail: { name: 'Detail' } }) });
  const at = (path: string) => router.resolve(path);
  const component = (path: string) => (at(path).matched.at(-1)!.components!.default as { name: string }).name;
  assert.deepEqual([component(page), isModal(at(page) as unknown as RouteLike)], ['Page', false]);
  assert.deepEqual([component(`${page}/a%2Fb`), at(`${page}/a%2Fb`).meta, at(`${page}/a%2Fb`).params], ['Detail', { modal: 'full', kind: 'detail' }, { id: 'a/b' }]);
  assert.deepEqual(fallbackLayers(at(`${page}/${id}`) as unknown as RouteLike), { page });
  const flat = (items: NavItem[]): NavItem[] => items.flatMap(i => [i, ...flat(i.children ?? [])]);
  assert.deepEqual(flat(navigation).filter(i => isCurrentNavigation(i, `${page}/${id}`)).map(i => i.key), ['outboundMessages']);
  assert.match(await read('../src/setup/SetupHome.vue'), /to="\/setup\/outbound-messages"/);
  assert.match(await read('../src/router.ts'), /outboundMessages: OutboundMessages, outboundMessageDetail: OutboundMessageDetail/);
});

test('every setup.outbound key the pages use is in all five catalogs with the same placeholders, and Hebrew has its own words', async () => {
  const sources = await Promise.all(['setup/OutboundMessages.vue', 'setup/OutboundDeliveries.vue', 'setup/OutboundMessageDetail.vue', 'setup/OutboundSwitchModal.vue',
    'setup/outbound-messages.ts', 'setup/SetupHome.vue', 'app/navigation.ts'].map(file => read(`../src/${file}`)));
  const used = new Set(sources.flatMap(source => [...source.matchAll(/'(setup\.outbound\.[A-Za-z]+(?:\.[A-Za-z]+)?)'/g)].map(m => m[1]!)));
  for (const key of ['waiting', 'failed', 'state.pending', 'state.sending', 'state.failed', 'waitingOn.one', 'waitingOn.two', 'waitingOn.other', ...ERROR_CODES.map(code => `error.${code}`)]) used.add(`setup.outbound.${key}`);
  const english = await catalog('en_US'), hebrew = await catalog('iw');
  const placeholders = (text: string) => [...text.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort();
  for (const code of codes) {
    const messages = await catalog(code);
    const own = Object.keys(messages).filter(key => key.startsWith('setup.outbound.'));
    assert.deepEqual(own.toSorted(), [...used].sort(), `${code}: the keys the pages use, no more and no fewer`);
    for (const key of own) {
      assert.ok(messages[key]!.trim(), `${code}: ${key}`);
      assert.deepEqual(placeholders(messages[key]!), placeholders(english[key]!), `${code}: ${key}`);
    }
  }
  for (const key of used) assert.notEqual(hebrew[key], english[key], `iw: ${key}`);
});
