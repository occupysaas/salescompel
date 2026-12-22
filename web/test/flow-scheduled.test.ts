import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ApiError } from '../src/api.ts';
import { flowsApi, type ScheduledItem } from '../src/setup/flows-api.ts';
import { FlowScheduledState, scheduledRows } from '../src/setup/flow-scheduled.ts';

const t = (key: string) => key;
const item = (id: string, over: Partial<ScheduledItem> = {}): ScheduledItem => ({
  id, kind: 'path', path: 'Later', recordId: '006000000000001AAA', dueAt: '2030-01-02T03:04:05Z', state: 'pending', attempts: 0, error: '', ...over });

async function withServer(run: (load: (path: string) => Promise<any>, render: (c: unknown, props: Record<string, unknown>) => Promise<string>) => Promise<void>) {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    i18n.global.locale.value = 'en_US';
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const render = (c: unknown, props: Record<string, unknown>) => { const app = createSSRApp({ render: () => h(c as never, props) }); app.use(router).use(i18n); return renderToString(app); };
    await run(async path => (await server.ssrLoadModule(path)).default, render);
  } finally { await server.close(); }
}
const stripMarkup = (html: string) => { let out = '', inTag = false; for (const ch of html) { if (ch === '<') inTag = true; else if (ch === '>' && inTag) { inTag = false; out += ' '; } else if (!inTag) out += ch; } return out; };
const text = (html: string) => stripMarkup(html).replace(/&#39;/g, "'").replace(/&amp;/g, '&').replace(/\s+/g, ' ').trim();

test('the client lists and deletes scheduled work with encoded names', async () => {
  const seen: string[] = [];
  const api = flowsApi(async (path, method = 'GET') => { seen.push(`${method} ${path}`); return { items: [] }; });
  assert.deepEqual(await api.listScheduled('My Flow/x'), []);
  await api.removeScheduled('My Flow/x', '0Sc1');
  assert.deepEqual(seen, ['GET candidate/flows/My%20Flow%2Fx/scheduled', 'DELETE candidate/flows/My%20Flow%2Fx/scheduled/0Sc1']);
});

test('rows show the path or schedule, the record, the due time, the state, attempts and error', () => {
  const rows = scheduledRows([
    item('a', { error: 'Limit Exceeded', state: 'failed', attempts: 3 }),
    item('b', { kind: 'schedule', path: '', recordId: '', state: 'running' }),
    item('c', { kind: 'schedule', path: '', recordId: '', state: 'pending' }),
  ], t, v => `at ${v}`);
  assert.deepEqual(rows, [
    { id: 'a', kind: 'setup.flows.scheduledKind.path', target: 'Later', record: '006000000000001AAA', due: 'at 2030-01-02T03:04:05Z', state: 'setup.flows.scheduledState.failed', attempts: 3, error: 'Limit Exceeded', canDelete: true },
    { id: 'b', kind: 'setup.flows.scheduledKind.schedule', target: '', record: '', due: 'at 2030-01-02T03:04:05Z', state: 'setup.flows.scheduledState.running', attempts: 0, error: '', canDelete: false },
    { id: 'c', kind: 'setup.flows.scheduledKind.schedule', target: '', record: '', due: 'at 2030-01-02T03:04:05Z', state: 'setup.flows.scheduledState.pending', attempts: 0, error: '', canDelete: false },
  ]);
});

test('a scheduled action without a due time shows what it waits for', async () => {
  const parked = item('p', { kind: 'process', path: 'W.One', dueAt: null });
  const [row] = scheduledRows([parked], t, v => `at ${v}`);
  assert.equal(row!.due, 'setup.flows.scheduledNoDate');
  assert.equal(row!.kind, 'setup.flows.scheduledKind.process');
  assert.equal(row!.canDelete, true);
  await withServer(async (load, render) => {
    const api = { listScheduled: async () => [parked, item('q', { kind: 'process', path: 'W.Two' })], removeScheduled: async () => {} };
    const state = new FlowScheduledState(t, api as never);
    await state.load('Close_Won');
    const html = await render(await load('/src/setup/FlowScheduled.vue'), { name: 'Close_Won', state });
    const rows = [...html.slice(html.indexOf('<tbody')).matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(r => [...r[1]!.matchAll(/<td\b[^>]*>([\s\S]*?)<\/td>/g)].map(c => text(c[1]!)));
    assert.deepEqual(rows[0]!.slice(0, 5), ['Scheduled action', 'W.One', '006000000000001AAA', 'When the date is set', 'Pending']);
    assert.match(rows[1]![3]!, /2030/);
  });
});

test('the state loads items, removes one and reports failures', async () => {
  let items = [item('a'), item('b', { state: 'failed' })];
  const calls: string[] = [];
  const api = { ...flowsApi(async () => undefined), listScheduled: async () => items, removeScheduled: async (_: string, id: string) => { calls.push(id); } };
  const state = new FlowScheduledState(t, api as never);
  await state.load('Close_Won');
  assert.deepEqual(state.items.map(i => i.id), ['a', 'b']);
  assert.equal(await state.remove('a'), true);
  assert.deepEqual(calls, ['a']);
  assert.deepEqual(state.items.map(i => i.id), ['b']);
  const refusing = new FlowScheduledState(t, { ...api, removeScheduled: async () => { throw new ApiError(409, 'CONFLICT'); } } as never);
  await refusing.load('Close_Won');
  assert.equal(await refusing.remove('a'), false);
  assert.ok(refusing.deleteError);
  assert.deepEqual(refusing.items.map(i => i.id), ['a', 'b']);
  const broken = new FlowScheduledState(t, { ...api, listScheduled: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS'); } } as never);
  await broken.load('Close_Won');
  assert.equal(broken.error, 'setup.flows.noAccess');
  assert.deepEqual(broken.items, []);
});

test('the Scheduled work section renders a table with delete actions, or the empty state', async () => {
  await withServer(async (load, render) => {
    const Scheduled = await load('/src/setup/FlowScheduled.vue');
    const api = { listScheduled: async () => [item('a', { state: 'failed', attempts: 2, error: 'Boom' }), item('b', { kind: 'schedule', path: '', recordId: '', state: 'running' }), item('c', { kind: 'schedule', path: '', recordId: '', state: 'pending' })], removeScheduled: async () => {} };
    const state = new FlowScheduledState(t, api as never);
    await state.load('Close_Won');
    const html = await render(Scheduled, { name: 'Close_Won', state });
    assert.match(text(html), /Scheduled work/);
    const rows = [...html.slice(html.indexOf('<tbody')).matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(r => [...r[1]!.matchAll(/<td\b[^>]*>([\s\S]*?)<\/td>/g)].map(c => text(c[1]!)));
    assert.equal(rows.length, 3);
    assert.deepEqual(rows[0]!.slice(0, 2), ['Scheduled path', 'Later']);
    assert.equal(rows[0]![2], '006000000000001AAA');
    assert.deepEqual(rows[0]!.slice(4), ['Failed', '2', 'Boom', 'Delete']);
    assert.equal(rows[1]![4], 'Running');
    assert.equal(rows[1]![7], '', 'a running item has no delete action');
    assert.equal(rows[2]![4], 'Pending');
    assert.equal(rows[2]![7], '', 'a schedule row has no delete action');
    assert.match(html, /aria-label="Delete scheduled work Later"/);
    const empty = new FlowScheduledState(t, { ...api, listScheduled: async () => [] } as never);
    await empty.load('Close_Won');
    const none = await render(Scheduled, { name: 'Close_Won', state: empty });
    assert.doesNotMatch(none, /<table/);
    assert.match(none, /role="status"[^>]*>No pending or failed scheduled work</);
  });
});
