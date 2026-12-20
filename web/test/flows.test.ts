import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ApiError } from '../src/api.ts';
import { FlowDetailState, FlowListState, groupReasons, VERSION_PAGE } from '../src/setup/flow-state.ts';
import { flowsApi, type Flow, type FlowDetail, type FlowReason, type FlowsApi, type FlowVersion } from '../src/setup/flows-api.ts';
import { fallbackLayers } from '../src/app/modal-layers.ts';

// The state's messages only matter for errors here: a stand-in that returns the key.
const t = (key: string) => key;
const reason = (element: string, name: string, message = 'Not runnable yet'): FlowReason => ({ element, name, code: 'runtime-missing', message });
const version = (number: number, over: Partial<FlowVersion> = {}): FlowVersion => ({
  number, status: 'Inactive', declaredStatus: '', label: `v${number}`, processType: 'AutoLaunchedFlow', triggerType: 'RecordAfterSave',
  deployedBy: '005000000000001AAA', deployedAt: '2026-12-01T10:30:00Z', report: { supported: false, reasons: [reason('processType', 'AutoLaunchedFlow')] }, ...over });
const detail = (versions: FlowVersion[], over: Partial<FlowDetail> = {}): FlowDetail => ({
  apiName: 'Close_Won', label: 'Close won', description: 'Marks won deals', activeVersion: null, latestVersion: versions.length,
  processType: 'AutoLaunchedFlow', triggerType: 'RecordAfterSave', versions, ...over });
// Version 1 runs; version 2 can't (three reasons, two of them record updates); version 3 could.
const threeVersions = () => detail([
  version(1, { status: 'Active', declaredStatus: 'Active', report: { supported: true, reasons: [] } }),
  version(2, { report: { supported: false, reasons: [reason('recordUpdates', 'Update_Stage'), reason('processType', 'AutoLaunchedFlow', 'This flow type does not run yet'), reason('recordUpdates', 'Update_Owner')] } }),
  version(3, { report: { supported: true, reasons: [] } }),
], { activeVersion: 1 });
function fakeApi(over: Partial<FlowsApi> = {}): FlowsApi {
  return { list: async () => [], get: async () => threeVersions(), activate: async () => threeVersions(), deactivate: async () => threeVersions(), listScheduled: async () => [], removeScheduled: async () => {}, ...over };
}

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
// The visible text of rendered markup, tags as spaces.
const text = (html: string) => html.replace(/<!--[\s\S]*?-->/g, '').replace(/<[^>]+>/g, ' ').replace(/&#39;/g, "'").replace(/&amp;/g, '&').replace(/\s+/g, ' ').trim();
// The markup of each rendered version, in screen order.
const versionBlocks = (html: string) => html.split('data-version="').slice(1);
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

test('the client calls the flow endpoints with encoded names', async () => {
  const seen: string[] = [];
  const api = flowsApi(async (path, method = 'GET') => { seen.push(`${method} ${path}`); return {}; });
  await api.list(); await api.get('My Flow/x'); await api.activate('My Flow/x', 3); await api.deactivate('Close_Won');
  assert.deepEqual(seen, ['GET candidate/flows', 'GET candidate/flows/My%20Flow%2Fx', 'POST candidate/flows/My%20Flow%2Fx/versions/3/activate', 'POST candidate/flows/Close_Won/deactivate']);
});

test('the flows list shows label, API name, type, the active version or None, and the latest', async () => {
  const flows: Flow[] = [
    { apiName: 'Close_Won', label: 'Close won', description: '', processType: 'AutoLaunchedFlow', triggerType: 'RecordAfterSave', activeVersion: null, latestVersion: 3 },
    { apiName: 'Intake', label: 'Intake', description: '', processType: 'Flow', triggerType: '', activeVersion: 2, latestVersion: 2 },
  ];
  await withServer(async (load, render) => {
    const Flows = await load('/src/setup/Flows.vue');
    const state = new FlowListState(t, fakeApi({ list: async () => flows }));
    await state.load();
    const html = await render(Flows, { state });
    const body = html.slice(html.indexOf('<tbody'));
    const rows = [...body.matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(row => [...row[1]!.matchAll(/<t[hd]\b[^>]*>([\s\S]*?)<\/t[hd]>/g)].map(cell => text(cell[1]!)));
    assert.deepEqual(rows, [['Close won', 'Close_Won', 'AutoLaunchedFlow · RecordAfterSave', 'None', '3'], ['Intake', 'Intake', 'Flow', '2', '2']]);
    assert.match(html, /href="[^"]*\/setup\/flows\/Close_Won"/);
    assert.match(text(html), /Setup › Flows/);
    const empty = new FlowListState(t, fakeApi());
    await empty.load();
    const none = await render(Flows, { state: empty });
    assert.doesNotMatch(none, /<table/);
    assert.match(none, /role="status"[^>]*>No flows have been deployed yet\.</);
  });
});

test('the list and the detail name the type of a process, and show any other type as it is', async () => {
  const flow = (apiName: string, processType: string): Flow => ({ apiName, label: '', description: '', processType, triggerType: '', activeVersion: null, latestVersion: 1 });
  const want: [string, string][] = [['Workflow', 'Process'], ['InvocableProcess', 'Process (launched by another process)'], ['CustomEvent', 'CustomEvent'], ['toString', 'toString']];
  await withServer(async (load, render) => {
    const Flows = await load('/src/setup/Flows.vue'), Detail = await load('/src/setup/FlowDetail.vue');
    const list = new FlowListState(t, fakeApi({ list: async () => want.map(([type], i) => flow(`F${i}`, type)) }));
    await list.load();
    const html = await render(Flows, { state: list });
    const types = [...html.slice(html.indexOf('<tbody')).matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(row => text([...row[1]!.matchAll(/<td\b[^>]*>([\s\S]*?)<\/td>/g)][1]![1]!));
    assert.deepEqual(types, want.map(([, label]) => label));
    for (const [processType, label] of want) {
      const state = new FlowDetailState(t, fakeApi({ get: async () => detail([version(1)], { processType, triggerType: '' }) }));
      await state.load('Close_Won');
      assert.match(text(await render(Detail, { name: 'Close_Won', state })), new RegExp(`Description Marks won deals Type ${escape(label)} Versions`));
    }
    const none = new FlowDetailState(t, fakeApi({ get: async () => detail([], { processType: '', triggerType: '' }) }));
    await none.load('Close_Won');
    assert.match(text(await render(Detail, { name: 'Close_Won', state: none })), /Marks won deals Versions/, 'a flow without versions has no type');
  });
});

test('a list that fails to load shows the error and no rows', async () => {
  const state = new FlowListState(t, fakeApi({ list: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS'); } }));
  await state.load();
  assert.equal(state.error, 'setup.flows.noAccess');
  assert.deepEqual(state.flows, []);
});

test('reasons group by element in the order each element first appears', () => {
  const groups = groupReasons([reason('recordUpdates', 'A'), reason('processType', 'B'), reason('recordUpdates', 'C')]);
  assert.deepEqual(groups.map(g => [g.element, g.reasons.map(r => r.name)]), [['recordUpdates', ['A', 'C']], ['processType', ['B']]]);
});

test('the detail is a full-page modal listing each version with real and declared status, deployer, time and grouped reasons', async () => {
  await withServer(async (load, render) => {
    const Detail = await load('/src/setup/FlowDetail.vue');
    const state = new FlowDetailState(t, fakeApi());
    await state.load('Close_Won');
    const html = await render(Detail, { name: 'Close_Won', state });
    assert.match(html, /<dialog\b[^>]*class="sc-modal full"/);
    assert.equal(text(/<h2\b[^>]*>([\s\S]*?)<\/h2>/.exec(html)?.[1] ?? ''), 'Close won');
    assert.match(text(html), /API name Close_Won Description Marks won deals/);
    const [v3, v2, v1] = versionBlocks(html) as [string, string, string];
    assert.ok(v3.startsWith('3"') && v2.startsWith('2"') && v1.startsWith('1"'), 'newest first');
    const when = new Intl.DateTimeFormat('en-US', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date('2026-12-01T10:30:00Z')).replace(/\s+/g, ' ');
    assert.ok(text(v2).includes(`Version 2 Status Inactive Declared in source None Deployed by 005000000000001AAA Deployed on ${when}`), text(v2));
    assert.ok(text(v1).includes('Version 1 Status Active Declared in source Active'), text(v1));
    assert.match(text(v1), /Can run/);
    assert.match(text(v3), /Can run/);
    const groups = [...v2.matchAll(/<h5\b[^>]*>([\s\S]*?)<\/h5>\s*<ul\b[^>]*>([\s\S]*?)<\/ul>/g)].map(m => [text(m[1]!), [...m[2]!.matchAll(/<li\b[^>]*>([\s\S]*?)<\/li>/g)].map(li => text(li[1]!))]);
    assert.deepEqual(groups, [
      ['recordUpdates', ['Update_Stage Not runnable yet', 'Update_Owner Not runnable yet']],
      ['processType', ['AutoLaunchedFlow This flow type does not run yet']],
    ]);
    assert.match(html, /<footer\b[^>]*>(?:(?!<\/footer>)[\s\S])*>Close<\/button>/, 'the footer offers Close');
  });
});

test('Activate is disabled with the reason as its description when the check fails, and enabled when it passes', async () => {
  await withServer(async (load, render) => {
    const Detail = await load('/src/setup/FlowDetail.vue');
    const state = new FlowDetailState(t, fakeApi());
    await state.load('Close_Won');
    const html = await render(Detail, { name: 'Close_Won', state });
    const [v3, v2, v1] = versionBlocks(html) as [string, string, string];
    const refused = /<button\b([^>]*)>Activate version 2<\/button>/.exec(v2)?.[1];
    assert.ok(refused, 'version 2 has an Activate button');
    assert.match(refused, /\sdisabled(?:[\s=>]|$)/);
    const described = /aria-describedby="([^"]+)"/.exec(refused)?.[1];
    assert.ok(described);
    const target = [...html.matchAll(new RegExp(`\\sid="${escape(described)}"[^>]*>([^<]*)<`, 'g'))];
    assert.equal(target.length, 1);
    assert.equal(target[0]![1], 'Can’t be activated. Parts not supported yet: 3.');
    const allowed = /<button\b([^>]*)>Activate version 3<\/button>/.exec(v3)?.[1];
    assert.ok(allowed !== undefined, 'version 3 has an Activate button');
    assert.doesNotMatch(allowed, /\sdisabled(?:[\s=>]|$)/);
    assert.doesNotMatch(allowed, /aria-describedby/);
    assert.doesNotMatch(v1, /Activate version 1/, 'the active version has no Activate');
  });
});

test('Deactivate shows only when a version is active', async () => {
  await withServer(async (load, render) => {
    const Detail = await load('/src/setup/FlowDetail.vue');
    const active = new FlowDetailState(t, fakeApi());
    await active.load('Close_Won');
    assert.match(await render(Detail, { name: 'Close_Won', state: active }), />Deactivate<\/button>/);
    const inactive = new FlowDetailState(t, fakeApi({ get: async () => ({ ...threeVersions(), activeVersion: null, versions: [version(1), version(2)] }) }));
    await inactive.load('Close_Won');
    assert.doesNotMatch(await render(Detail, { name: 'Close_Won', state: inactive }), /Deactivate/);
  });
});

test('a refused activation shows the report grouped by element and leaves the version inactive', async () => {
  const refusal = new ApiError(409, 'FLOW_NOT_SUPPORTED');
  refusal.flowReport = { supported: false, reasons: [reason('recordUpdates', 'Update_Stage'), reason('recordUpdates', 'Update_Owner')] };
  const state = new FlowDetailState(t, fakeApi({ activate: async () => { throw refusal; } }));
  await state.load('Close_Won');
  assert.equal(await state.activate(2), false);
  assert.deepEqual(state.refusal, refusal.flowReport);
  assert.equal(state.refusedVersion, 2);
  assert.equal(state.actionError, '');
  assert.equal(state.flow?.activeVersion, 1);
  assert.equal(state.flow?.versions.find(v => v.number === 2)?.status, 'Inactive');
  await withServer(async (load, render) => {
    const html = await render(await load('/src/setup/FlowDetail.vue'), { name: 'Close_Won', state });
    const alert = /<div\b[^>]*role="alert"[^>]*>([\s\S]*?)<\/ul>\s*<\/div>/.exec(html)?.[1];
    assert.ok(alert, 'the report is in an alert');
    assert.equal(text(alert + '</ul>'), 'Version 2 was not activated. Parts not supported yet: 2. recordUpdates Update_Stage Not runnable yet Update_Owner Not runnable yet');
    assert.ok(versionBlocks(html)[1]!.startsWith('2"'));
    assert.ok(text(versionBlocks(html)[1]!).includes('Version 2 Status Inactive'));
  });
});

test('another failed action shows the request error; a successful one shows the returned flow', async () => {
  const failing = new FlowDetailState(t, fakeApi({ deactivate: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS'); } }));
  await failing.load('Close_Won');
  assert.equal(await failing.deactivate(), false);
  assert.equal(failing.actionError, 'setup.flows.noAccess');
  assert.equal(failing.refusal, null);
  assert.equal(failing.flow?.activeVersion, 1);
  let release: (flow: FlowDetail) => void = () => undefined;
  const calls: string[] = [];
  const state = new FlowDetailState(t, fakeApi({ activate: async (name, n) => { calls.push(`${name}:${n}`); return new Promise(resolve => { release = resolve; }); } }));
  await state.load('Close_Won');
  const pending = state.activate(3);
  assert.equal(state.busy, true);
  assert.equal(await state.activate(3), false, 'a second request waits for the first');
  release({ ...threeVersions(), activeVersion: 3, versions: threeVersions().versions.map(v => ({ ...v, status: (v.number === 3 ? 'Active' : 'Inactive') as FlowVersion['status'] })) });
  assert.equal(await pending, true);
  assert.deepEqual(calls, ['Close_Won:3']);
  assert.equal(state.busy, false);
  assert.equal(state.flow?.activeVersion, 3);
  assert.equal(state.visible[0]?.status, 'Active');
});

test('a long version list shows 20 at a time, newest first, with Show more', async () => {
  const many = detail(Array.from({ length: 25 }, (_, i) => version(i + 1)));
  const state = new FlowDetailState(t, fakeApi({ get: async () => many }));
  await state.load('Close_Won');
  assert.equal(VERSION_PAGE, 20);
  assert.equal(state.visible.length, 20);
  assert.equal(state.visible[0]?.number, 25);
  assert.equal(state.visible[19]?.number, 6);
  assert.equal(state.hasMore, true);
  await withServer(async (load, render) => {
    const Detail = await load('/src/setup/FlowDetail.vue');
    let html = await render(Detail, { name: 'Close_Won', state });
    assert.equal(versionBlocks(html).length, 20);
    assert.ok(versionBlocks(html)[0]!.startsWith('25"'));
    assert.match(html, /data-load-more[^>]*>Show more<\/button>/);
    state.showMore();
    html = await render(Detail, { name: 'Close_Won', state });
    assert.equal(versionBlocks(html).length, 25);
    assert.ok(versionBlocks(html)[24]!.startsWith('1"'));
    assert.doesNotMatch(html, /Show more/);
  });
});

test('a flow modal falls back to the flows list', () => {
  const route = (path: string) => ({ path, fullPath: path, params: { name: 'X' }, query: {}, meta: { modal: 'full', kind: 'detail' } });
  assert.deepEqual(fallbackLayers(route('/setup/flows/X') as never), { page: '/setup/flows' });
});
