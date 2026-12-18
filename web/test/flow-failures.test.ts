import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import * as Vue from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ApiError } from '../src/api.ts';
import { bootstrap, endSession } from '../src/session.ts';
import { appRoutes } from '../src/app/routes.ts';
import { fallbackLayers, isModal, type RouteLike } from '../src/app/modal-layers.ts';
import { EMAIL_STATUSES, SOURCES, flowFailuresApi, type FlowFailure, type FlowFailuresApi } from '../src/setup/flow-failures-api.ts';
import { FlowFailuresState, acquireFlowFailures, emailStatusKey, parseRecipients, releaseFlowFailures, sourceKey } from '../src/setup/flow-failures.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const t = (key: string) => key;
const entry = (id: string, over: Partial<FlowFailure> = {}): FlowFailure => ({
  id, flow: 'Case_Notify', version: 3, element: 'Call_Child > Send_Mail', elementKind: 'actionCalls', code: 'INVALID_INPUT', message: '0 recipients',
  source: 'after-save', recordId: '500000000000001AAA', runAs: '005000000000001AAA', runAsName: 'Ada', interviewGuid: 'guid-1', emailStatus: 'queued', failedAt: '2026-12-18T11:30:00Z', ...over });
const page = (ids: string[], more = false) => ({ items: ids.map(id => entry(id)), more });
const flows = [{ apiName: 'Case_Notify', label: 'Case notify' }, { apiName: 'Intake', label: 'Intake' }];
function fakeApi(over: Partial<FlowFailuresApi> = {}): FlowFailuresApi {
  return { list: async () => page(['a', 'b']), remove: async () => {}, recipients: async () => [], setRecipients: async list => list, ...over };
}
const make = (over: Partial<FlowFailuresApi> = {}, listFlows: () => Promise<unknown> = async () => flows) => Vue.reactive(new FlowFailuresState(t, fakeApi(over), { list: listFlows } as never)) as FlowFailuresState;
function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(r => { resolve = r; }); return { promise, resolve }; }
const refusal = (status: number, code: string, message: string) => Object.assign(new ApiError(status, code), { message });
const settle = async () => { await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
const ids = (state: FlowFailuresState) => state.items.map(i => i.id);
const routerAt = async (path: string) => { const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push(path); return router; };

async function withServer(run: (load: (path: string) => Promise<any>, render: (c: unknown, props: Record<string, unknown>) => Promise<string>) => Promise<void>) {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    i18n.global.locale.value = 'en_US';
    const router = await routerAt('/');
    await run(async path => (await server.ssrLoadModule(path)).default, (c, props) => renderToString(Vue.createSSRApp({ render: () => Vue.h(c as never, props) }).use(router).use(i18n)));
  } finally { await server.close(); }
}
const stripMarkup = (html: string) => { let out = '', inTag = false; for (const ch of html) { if (ch === '<') inTag = true; else if (ch === '>' && inTag) { inTag = false; out += ' '; } else if (!inTag) out += ch; } return out; };
const text = (html: string) => stripMarkup(html).replace(/&#39;/g, "'").replace(/&gt;/g, '>').replace(/&lt;/g, '<').replace(/&amp;/g, '&').replace(/\s+/g, ' ').replace(/ ,/g, ',').trim();

test('the failed interviews client builds its requests', async () => {
  const seen: unknown[] = [];
  const api = flowFailuresApi(async (path, method = 'GET', data) => { seen.push([method, path, data]); return path.endsWith('Email') ? { recipients: ['a'] } : { items: [], more: false }; });
  await api.list(); await api.list('My Flow/x', 'id 1'); await api.remove('a/b');
  assert.deepEqual(await api.recipients(), ['a']);
  assert.deepEqual(await api.setRecipients([]), ['a']);
  assert.deepEqual(seen, [
    ['GET', 'candidate/flowFailures', undefined],
    ['GET', 'candidate/flowFailures?flow=My+Flow%2Fx&before=id+1', undefined],
    ['DELETE', 'candidate/flowFailures/a%2Fb', undefined],
    ['GET', 'candidate/flowErrorEmail', undefined],
    ['PUT', 'candidate/flowErrorEmail', { recipients: [] }],
  ]);
});

test('failed interviews load, page after the last entry and filter by flow', async () => {
  const calls: string[][] = [];
  const state = make({ list: async (flow = '', before = '') => { calls.push([flow, before]); return before ? page(['c']) : page(['a', 'b'], true); } });
  const loading = state.load();
  assert.equal(state.loading, true);
  await loading;
  assert.deepEqual([ids(state), state.hasMore, state.loading], [['a', 'b'], true, false]);
  await state.more();
  assert.deepEqual([ids(state), state.hasMore], [['a', 'b', 'c'], false]);
  await state.more();
  await state.load('Intake');
  assert.equal(state.flow, 'Intake');
  assert.deepEqual(calls, [['', ''], ['', 'b'], ['Intake', '']]);
});

test('a refresh keeps the rows on screen and reloads as many as were shown', async () => {
  let second = page(['c']);
  const state = make({ list: async (_flow = '', before = '') => before ? second : page(['a', 'b'], true) });
  await state.load('Intake'); await state.more();
  second = page(['d']);
  const refreshing = state.load(undefined, true);
  assert.deepEqual(ids(state), ['a', 'b', 'c']);
  await refreshing;
  assert.deepEqual([ids(state), state.flow], [['a', 'b', 'd'], 'Intake']);
});

test('a stale page of failed interviews is ignored', async () => {
  const first = deferred<ReturnType<typeof page>>(), next = deferred<ReturnType<typeof page>>();
  const state = make({ list: (flow = '', before = '') => before ? next.promise : flow ? Promise.resolve(page(['new'], true)) : first.promise });
  const old = state.load('');
  await state.load('Intake');
  first.resolve(page(['old'])); await old;
  assert.deepEqual([ids(state), state.loading], [['new'], false]);
  const more = state.more();
  await state.load('Intake');
  next.resolve(page(['late'])); await more;
  assert.deepEqual([ids(state), state.hasMore], [['new'], true]);
});

test('a failed load or Show more leaves the error and no rows, and a retry reloads the list', async () => {
  const denied = make({ list: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS'); } });
  await denied.load();
  assert.deepEqual([denied.error, ids(denied), denied.loading], ['setup.flows.noAccess', [], false]);
  // Another admin deleted the last entry shown, so the server can't page after it.
  const state = make({ list: async (_flow = '', before = '') => { if (before) throw refusal(400, 'INVALID_INPUT', 'before must be the id of a log entry'); return page(['a'], true); } });
  await state.load('Intake'); await state.more();
  assert.deepEqual([state.error, ids(state), state.hasMore], ['before must be the id of a log entry', [], false]);
  await state.load();
  assert.deepEqual([state.error, ids(state), state.flow], ['', ['a'], 'Intake']);
});

test('delete removes the failed interview; a failure keeps it with an error', async () => {
  const removed: string[] = [];
  const state = make({ remove: async id => { removed.push(id); } });
  await state.load();
  assert.equal(await state.remove('a'), true);
  assert.deepEqual([removed, ids(state), state.deleting], [['a'], ['b'], false]);
  const refusing = make({ remove: async () => { throw new ApiError(404, 'NOT_FOUND'); } });
  await refusing.load();
  assert.equal(await refusing.remove('a'), false);
  assert.ok(refusing.deleteError);
  assert.deepEqual([ids(refusing), refusing.deleting], [['a', 'b'], false]);
});

test('Show more asks after the last entry still shown, never a deleted one', async () => {
  const asked: string[] = [];
  const state = make({ list: async (_flow = '', before = '') => { asked.push(before); return before ? page(['c']) : page(['a', 'b'], true); } });
  await state.load(); await state.remove('b'); await state.more();
  assert.deepEqual([asked, ids(state)], [['', 'a'], ['a', 'c']]);
  asked.length = 0;
  const emptied = make({ list: async (_flow = '', before = '') => { asked.push(before); return asked.length === 1 ? page(['x'], true) : page(['y']); } });
  await emptied.load(); await emptied.remove('x'); await settle();
  assert.deepEqual([asked, ids(emptied)], [['', ''], ['y']], 'deleting the only row shown loads what follows');
});

test('a deleted entry does not return with an answer that was already on its way', async () => {
  const answer = deferred<ReturnType<typeof page>>();
  let wait = false;
  const state = make({ list: async () => wait ? answer.promise : page(['a', 'b']) });
  await state.load();
  wait = true;
  const refreshing = state.load(undefined, true);
  await state.remove('a');
  answer.resolve(page(['a', 'b'])); await refreshing;
  assert.deepEqual(ids(state), ['b']);
});

test('the flow filter offers every flow, and an unknown one as its own option', async () => {
  const state = make();
  await state.loadFlows();
  assert.deepEqual([state.flowOptions, state.selectedFlow], [['Case_Notify', 'Intake'], '']);
  await state.load('case_notify');
  assert.deepEqual([state.flowOptions, state.selectedFlow], [['Case_Notify', 'Intake'], 'Case_Notify'], 'names match without regard to case');
  await state.load('Gone');
  assert.deepEqual([state.flowOptions, state.selectedFlow], [['Case_Notify', 'Intake', 'Gone'], 'Gone']);
  const failing = make({}, async () => { throw new ApiError(403, 'X'); });
  await failing.load('Gone'); await failing.loadFlows();
  assert.deepEqual([failing.flowsError, failing.flowOptions, failing.flowsLoading], ['setup.flows.noAccess', ['Gone'], false]);
});

test('recipients load and save; a refusal keeps the old ones', async () => {
  const state = make({ recipients: async () => ['a@example.com'], setRecipients: async list => { if (list.includes('bad')) throw refusal(400, 'INVALID_INPUT', 'Not an address'); return list.slice(0, 1); } });
  assert.equal(state.recipients, null);
  await state.loadRecipients();
  assert.deepEqual(state.recipients, ['a@example.com']);
  assert.equal(await state.saveRecipients(['bad']), false);
  assert.deepEqual([state.recipients, state.saveError, state.saving], [['a@example.com'], 'Not an address', false]);
  assert.equal(await state.saveRecipients(['b@example.com', 'B@example.com']), true);
  assert.deepEqual([state.recipients, state.saveError], [['b@example.com'], ''], 'the answer is what was stored');
  const denied = make({ recipients: async () => { throw new ApiError(403, 'X'); } });
  await denied.loadRecipients();
  assert.deepEqual([denied.recipients, denied.recipientsError, denied.recipientsLoading], [null, 'setup.flows.noAccess', false]);
  assert.deepEqual(parseRecipients(' a@example.com \r\n\n  \nb@example.com'), ['a@example.com', 'b@example.com']);
});

test('the server’s own words for refused recipients reach the state', async ctx => {
  const message = 'There can be at most 20 recipients';
  ctx.mock.method(globalThis, 'fetch', async (path: string) => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } })
    : Response.json([{ errorCode: 'INVALID_INPUT', message }], { status: 400 }));
  ctx.after(() => endSession());
  await bootstrap();
  const state = new FlowFailuresState(t);
  assert.equal(await state.saveRecipients(['x']), false);
  assert.equal(state.saveError, message);
});

test('each email status and source has a label in every catalog', async () => {
  const { languages } = JSON.parse(await readFile(new URL('../../locales/languages.json', import.meta.url), 'utf8'));
  assert.equal(languages.length, 5);
  for (const { code } of languages) {
    const catalog = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
    for (const key of [...EMAIL_STATUSES.map(emailStatusKey), ...SOURCES.map(sourceKey)]) assert.ok(catalog[key], `${code}: ${key}`);
  }
  const spec = await readFile(new URL('../../api/candidate-openapi.yaml', import.meta.url), 'utf8');
  const schema = spec.slice(spec.indexOf('\n    CandidateFlowFailure:'), spec.indexOf('\n    CandidateFlowErrorEmail:'));
  const enums = [...schema.matchAll(/enum: \[([^\]]*)\]/g)].map(m => m[1]!.split(',').map(v => v.trim().replace(/^"|"$/g, '')));
  assert.deepEqual(enums, [[...SOURCES], [...EMAIL_STATUSES]], 'the labels cover what the API can answer');
});

test('failed interviews are a page, and an entry a full-page detail over it', () => {
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const at = (path: string) => router.resolve(path) as unknown as RouteLike;
  assert.equal(isModal(at('/setup/flow-failures?flow=Intake')), false);
  assert.deepEqual(at('/setup/flow-failures/x').meta, { modal: 'full', kind: 'detail' });
  assert.deepEqual(fallbackLayers(at('/setup/flow-failures/x')), { page: '/setup/flow-failures' });
  const props = router.resolve('/setup/flow-failures?flow=Intake').matched.at(-1)!.props.default as (to: unknown) => unknown;
  assert.deepEqual(props(at('/setup/flow-failures?flow=Intake')), { flow: 'Intake' });
  assert.deepEqual(props(at('/setup/flow-failures')), { flow: '' });
});

test('the page and the detail share one state until both are gone', () => {
  const first = acquireFlowFailures(t);
  assert.equal(acquireFlowFailures(t), first);
  releaseFlowFailures();
  assert.equal(acquireFlowFailures(t), first);
  releaseFlowFailures(); releaseFlowFailures();
  assert.notEqual(acquireFlowFailures(t), first);
  releaseFlowFailures();
});

test('the failed interviews page shows rows, the filter, the recipients and messages as text', async () => {
  await withServer(async (load, render) => {
    const Failures = await load('/src/setup/FlowFailures.vue');
    const state = make({ list: async () => ({ items: [entry('a', { message: 'Bad <b>bold</b>' }), entry('b', { element: '', message: '' })], more: true }) });
    await Promise.all([state.load('Gone'), state.loadFlows(), state.loadRecipients()]);
    const html = await render(Failures, { flow: 'Gone', state });
    const rows = [...html.slice(html.indexOf('<tbody')).matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(r => [...r[1]!.matchAll(/<t[hd]\b[^>]*>([\s\S]*?)<\/t[hd]>/g)].map(c => text(c[1]!)));
    const when = new Intl.DateTimeFormat('en-US', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date('2026-12-18T11:30:00Z')).replace(/\s+/g, ' ');
    assert.deepEqual(rows, [[when, 'Case_Notify', 'Call_Child > Send_Mail', 'Bad <b>bold</b>', 'Delete'], [when, 'Case_Notify', 'The flow didn’t start', 'INVALID_INPUT', 'Delete']]);
    assert.doesNotMatch(html, /<b>/);
    assert.match(html, /href="[^"]*\/setup\/flow-failures\/a"/);
    assert.match(text(html), /Error emails go to: the user who last deployed the flow Change/);
    assert.match(text(html), /All flows Case_Notify Intake Gone/);
    assert.match(html, /data-load-more[^>]*>Show more</);
    const named = make({ list: async () => page([]), recipients: async () => ['a@example.com', 'b@example.com'] });
    await Promise.all([named.load(), named.loadRecipients()]);
    const none = await render(Failures, { flow: '', state: named });
    assert.match(text(none), /Error emails go to: a@example\.com, b@example\.com Change/);
    assert.match(none, /role="status"[^>]*>No failed flow interviews</);
    assert.doesNotMatch(none, /<table/);
    assert.match(await render(await load('/src/setup/SetupHome.vue'), {}), /href="[^"]*\/setup\/flow-failures"/);
  });
});

test('a flow’s detail links to its failed interviews', async () => {
  await withServer(async (load, render) => {
    const { FlowDetailState } = await import('../src/setup/flow-state.ts');
    const detail = new FlowDetailState(t, { get: async () => ({ ...flows[0], description: '', activeVersion: null, latestVersion: 0, processType: '', triggerType: '', versions: [] }) } as never);
    await detail.load('Case_Notify');
    const scheduled = { items: [], loading: false, error: '', cancel() {} };
    assert.match(await render(await load('/src/setup/FlowDetail.vue'), { name: 'Case_Notify', state: detail, scheduled }), /href="[^"]*\/setup\/flow-failures\?flow=Case_Notify"/);
  });
});

test('the failed interview detail shows every field, or the not-found message', async () => {
  await withServer(async (load, render) => {
    const Detail = await load('/src/setup/FlowFailureDetail.vue');
    const state = make({ list: async () => ({ items: [entry('a', { message: 'Bad <b>bold</b>', emailStatus: 'capped' }), entry('b', { recordId: '', runAsName: '', emailStatus: '' })], more: false }) });
    await state.load();
    const html = await render(Detail, { id: 'a', state });
    assert.match(html, /<dialog\b[^>]*class="sc-modal full"/);
    assert.doesNotMatch(html, /<b>/);
    const shown = text(html);
    for (const value of ['Case_Notify', 'Version 3', 'Call_Child > Send_Mail', 'actionCalls', 'INVALID_INPUT', 'Bad <b>bold</b>', 'Record saved, after the save', '500000000000001AAA', 'Ada', '005000000000001AAA', 'guid-1', 'Not sent: this flow version reached its hourly limit of error emails'])
      assert.ok(shown.includes(value), `${value} in ${shown}`);
    assert.match(text(await render(Detail, { id: 'b', state })), /Error email No error email was queued/);
    const missing = await render(Detail, { id: 'zzz', state });
    assert.match(text(missing), /Page not found/);
    assert.doesNotMatch(missing, /INVALID_INPUT/);
    const waiting = make({ list: () => new Promise(() => {}) });
    void waiting.load();
    const busy = await render(Detail, { id: 'a', state: waiting });
    assert.match(busy, /aria-busy="true"/); assert.match(busy, /aria-label="Loading…"/); assert.doesNotMatch(busy, /Page not found/);
    const failed = make({ list: async () => { throw new ApiError(403, 'X'); } });
    await failed.load();
    const error = await render(Detail, { id: 'a', state: failed });
    assert.match(error, /role="alert"/); assert.doesNotMatch(error, /Page not found/);
  });
});

const label = (el: FakeElement): string => el.text || el.children.map(label).join('');
const button = (root: FakeElement, name: string) => root.find('button').find(b => label(b) === name)!;
async function mountPage(ctx: Parameters<typeof mountSfc>[2], state: FlowFailuresState) {
  const router = await routerAt('/setup/flow-failures');
  return { router, ...await mountSfc('/src/setup/FlowFailures.vue', { flow: '', state }, ctx, await startServer(ctx), app => { app.use(router); }) };
}

test('a detail opened by its link loads the list first', async ctx => {
  const calls: string[] = [];
  const state = make({ list: async (flow = '') => { calls.push(flow); return page(['a']); } });
  const router = await routerAt('/setup/flow-failures/a');
  const { root } = await mountSfc('/src/setup/FlowFailureDetail.vue', { id: 'a', state }, ctx, await startServer(ctx), app => { app.use(router); });
  await settle();
  assert.deepEqual(calls, ['']);
  assert.ok(label(root).includes('0 recipients'));
});

test('the recipients form sends [] for the last modifier and the typed addresses for a list', async ctx => {
  const sent: string[][] = [];
  let refuse = false;
  const state = make({ recipients: async () => ['a@example.com'], setRecipients: async list => { sent.push(list); if (refuse) throw refusal(400, 'INVALID_INPUT', 'Refused address'); return list; } });
  await Promise.all([state.load(), state.loadRecipients()]);
  const { root } = await mountPage(ctx, state);
  const dialog = root.find('dialog').find(d => d.find('form').length)!;
  const open = async () => { button(root, 'setup.flowFailures.change').props.onClick(); await Vue.nextTick(); };
  const submit = async () => { await dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await Vue.nextTick(); };
  const radios = () => dialog.find('input'), typed = () => dialog.find('textarea')[0]!;
  await open();
  assert.equal(dialog.open, true);
  assert.deepEqual(radios().map(r => r.props.checked), [false, true], 'the form starts from the stored choice');
  assert.equal(typed().props.value, 'a@example.com');
  radios()[0]!.props.onChange(); await Vue.nextTick();
  await submit();
  assert.deepEqual([sent, dialog.open, state.recipients], [[[]], false, []]);
  await open();
  radios()[1]!.props.onChange(); await Vue.nextTick();
  assert.equal(button(dialog, 'action.save').props.disabled, true, 'a list needs an address');
  await submit();
  assert.equal(sent.length, 1);
  typed().props.onInput({ target: { value: ' b@example.com \n\n c@example.com' } }); await Vue.nextTick();
  refuse = true; await submit();
  assert.equal(dialog.open, true, 'a refusal keeps the form open');
  assert.ok(dialog.find('p').some(p => p.props.role === 'alert' && label(p) === 'Refused address'));
  assert.equal(typed().props.value, ' b@example.com \n\n c@example.com');
  refuse = false; await submit();
  assert.deepEqual([sent.at(-1), dialog.open], [['b@example.com', 'c@example.com'], false]);
});

test('closing the changed recipients form with the X asks first; Cancel does not', async ctx => {
  const state = make();
  await Promise.all([state.load(), state.loadRecipients()]);
  const { root } = await mountPage(ctx, state);
  const dialogs = root.find('dialog'), at = dialogs.findIndex(d => d.find('form').length), dialog = dialogs[at]!, leave = dialogs[at + 1]!;
  button(root, 'setup.flowFailures.change').props.onClick(); await Vue.nextTick();
  dialog.find('input')[1]!.props.onChange(); await Vue.nextTick();
  dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!.props.onClick(); await Vue.nextTick();
  assert.deepEqual([dialog.open, leave.open], [true, true]);
  await leave.find('button')[1]!.props.onClick(); await Vue.nextTick();
  assert.equal(dialog.open, true, 'Keep editing keeps the form');
  button(dialog, 'action.cancel').props.onClick(); await Vue.nextTick();
  assert.deepEqual([dialog.open, leave.open], [false, false]);
});

test('deleting a failed interview from the page confirms first, with the focus on Cancel', async ctx => {
  const removed: string[] = [];
  const state = make({ remove: async id => { removed.push(id); } });
  await state.load();
  const { root, focused } = await mountPage(ctx, state);
  button(root, 'setup.delete').props.onClick(); await Vue.nextTick();
  const confirm = root.find('dialog').find(d => d.open)!;
  assert.equal(focused(), button(confirm, 'action.cancel'));
  assert.deepEqual(removed, []);
  await button(confirm, 'setup.delete').props.onClick(); await Vue.nextTick();
  assert.deepEqual([removed, confirm.open, ids(state)], [['a'], false, ['b']]);
});

test('choosing a flow changes the address', async ctx => {
  const state = make();
  await Promise.all([state.load(), state.loadFlows()]);
  const { root, router } = await mountPage(ctx, state);
  const choose = (value: string) => root.find('select')[0]!.props.onChange({ target: { value } });
  await choose('Intake');
  assert.equal(router.currentRoute.value.fullPath, '/setup/flow-failures?flow=Intake');
  await choose('');
  assert.equal(router.currentRoute.value.fullPath, '/setup/flow-failures');
});
