import test, { afterEach, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ApiError } from '../src/api.ts';
import { bootstrap, signOut } from '../src/session.ts';
import { AssignmentRuleDetailState, AssignmentRuleListState, criterionLine } from '../src/setup/assignment-rule-state.ts';
import {
  assignmentRulesApi, type AssignmentEntry, type AssignmentReason, type AssignmentRule, type AssignmentRuleDetail, type AssignmentRulesApi,
} from '../src/setup/assignment-rules-api.ts';
import { fallbackLayers } from '../src/app/modal-layers.ts';
import { mountSfc, startServer } from './support/sfc-renderer.ts';

// The state's messages only matter for errors here: a stand-in that returns the key.
const t = (key: string) => key;
const ruleId = '01Q000000000001AAA';
const finding = (entry: number, message: string, code = 'queue-unsupported'): AssignmentReason => ({ rule: 'Web leads', entry, code, message });
// Listed out of order on purpose: the detail shows them by order.
const entries = (): AssignmentEntry[] => [
  { order: 2, assignedTo: 'Support_Queue', assignedToName: '', assignedToType: 'Queue', criteria: [], booleanFilter: '',
    formula: 'AND(ISBLANK(Phone), NOT(ISBLANK(Email)))', template: '' },
  { order: 1, assignedTo: '005000000000001AAA', assignedToName: 'Ada Lovelace', assignedToType: 'User',
    criteria: [{ field: 'LeadSource', operation: 'equals', value: 'Web', valueField: '' }, { field: 'Rating', operation: 'equals', value: '', valueField: 'Industry' }],
    booleanFilter: '1 AND 2', formula: '', template: 'unfiled$public/Lead_Notice' },
];
// Inactive, declared active, refused because entry 2 assigns a queue; a template warning on entry 1 and one for the rule.
const detail = (over: Partial<AssignmentRuleDetail> = {}): AssignmentRuleDetail => ({
  id: ruleId, object: 'Lead', name: 'Web leads', active: false, declaredActive: true, entries: entries(),
  report: { runs: false, reasons: [finding(2, 'Queues are not supported as assignees yet.')],
    warnings: [finding(1, 'The notification email is stored but not sent.', 'template-not-sent'), finding(0, 'Another rule is active.', 'rule-replaced')] },
  ...over });
const running = (over: Partial<AssignmentRuleDetail> = {}) => detail({ report: { runs: true, reasons: [], warnings: [] }, ...over });
function fakeApi(over: Partial<AssignmentRulesApi> = {}): AssignmentRulesApi {
  return { list: async () => [], get: async () => detail(), activate: async () => running({ active: true }), deactivate: async () => running(), ...over };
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
// The markup of each rendered entry, in screen order.
const entryBlocks = (html: string) => html.split('data-entry="').slice(1);
const footer = (html: string) => /<footer\b[^>]*>([\s\S]*?)<\/footer>/.exec(html)?.[1] ?? '';
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
async function renderDetail(state: AssignmentRuleDetailState): Promise<string> {
  let html = '';
  await withServer(async (load, render) => { html = await render(await load('/src/setup/AssignmentRuleDetail.vue'), { id: ruleId, state }); });
  return html;
}

const fetchBefore = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = fetchBefore; });

test('the client calls the assignment rule endpoints with encoded ids', async () => {
  const seen: string[] = [];
  const api = assignmentRulesApi(async (path, method = 'GET') => { seen.push(`${method} ${path}`); return {}; });
  await api.list(); await api.get('01Q/x y'); await api.activate('01Q/x y'); await api.deactivate(ruleId);
  assert.deepEqual(seen, ['GET candidate/assignmentRules', 'GET candidate/assignmentRules/01Q%2Fx%20y',
    'POST candidate/assignmentRules/01Q%2Fx%20y/activate', `POST candidate/assignmentRules/${ruleId}/deactivate`]);
});

test('the list shows each rule with its name, active and declared state, and the number of entries', async () => {
  const rules: AssignmentRule[] = [
    { id: ruleId, object: 'Lead', name: 'Web leads', active: false, declaredActive: true, entries: 2 },
    { id: '01Q000000000002AAA', object: 'Lead', name: 'Partner leads', active: true, declaredActive: true, entries: 1 },
    { id: '01Q000000000003AAA', object: 'Lead', name: 'Old rule', active: false, declaredActive: false, entries: 0 },
  ];
  await withServer(async (load, render) => {
    const List = await load('/src/setup/AssignmentRules.vue');
    const state = new AssignmentRuleListState(t, fakeApi({ list: async () => rules }));
    await state.load();
    const html = await render(List, { state });
    const body = html.slice(html.indexOf('<tbody'));
    const rows = [...body.matchAll(/<tr\b[^>]*>([\s\S]*?)<\/tr>/g)].map(row => [...row[1]!.matchAll(/<t[hd]\b[^>]*>([\s\S]*?)<\/t[hd]>/g)].map(cell => text(cell[1]!)));
    assert.deepEqual(rows, [['Web leads', 'No', 'Yes', '2'], ['Partner leads', 'Yes', 'Yes', '1'], ['Old rule', 'No', 'No', '0']]);
    assert.match(html, new RegExp(`href="[^"]*/setup/assignment-rules/${ruleId}"`));
    assert.match(text(html), /Setup › Assignment rules/);
    const empty = new AssignmentRuleListState(t, fakeApi());
    await empty.load();
    const none = await render(List, { state: empty });
    assert.doesNotMatch(none, /<table/);
    assert.match(none, /role="status"[^>]*>No Lead assignment rules have been deployed yet\.</);
  });
});

test('a list that fails to load shows the error and no rows', async () => {
  const state = new AssignmentRuleListState(t, fakeApi({ list: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS'); } }));
  await state.load();
  assert.equal(state.error, 'setup.assignmentRules.noAccess');
  assert.deepEqual(state.rules, []);
});

test('a criterion reads as field, operation and value, or the compared field', () => {
  assert.equal(criterionLine({ field: 'LeadSource', operation: 'equals', value: 'Web', valueField: '' }), 'LeadSource equals Web');
  assert.equal(criterionLine({ field: 'Rating', operation: 'equals', value: '', valueField: 'Industry' }), 'Rating equals Industry');
});

test('the detail is a full-page modal listing the entries in order with criteria, formula, assignee, notification note and findings', async () => {
  const state = new AssignmentRuleDetailState(t, fakeApi());
  await state.load(ruleId);
  const html = await renderDetail(state);
  assert.match(html, /<dialog\b[^>]*class="sc-modal full"/);
  assert.equal(text(/<h2\b[^>]*>([\s\S]*?)<\/h2>/.exec(html)?.[1] ?? ''), 'Web leads');
  assert.match(text(html), /Name Web leads Active No Active in the deployed file Yes/);
  const [first, second] = entryBlocks(html) as [string, string];
  assert.ok(first.startsWith('1"') && second.startsWith('2"'), 'entries in order');
  assert.ok(text(first).includes('Entry 1 Assigned to Ada Lovelace Assignee type User Criteria LeadSource equals Web Rating equals Industry Filter logic: 1 AND 2'), text(first));
  assert.ok(text(first).includes('Notification email stored, not sent Warning: The notification email is stored but not sent.'), text(first));
  assert.doesNotMatch(text(first), /Queues are not supported/);
  assert.ok(text(second).includes('Entry 2 Assigned to Support_Queue Assignee type Queue Formula AND(ISBLANK(Phone), NOT(ISBLANK(Email)))'), text(second));
  assert.match(second, /<code\b[^>]*\sdir="ltr"[^>]*>AND\(ISBLANK\(Phone\), NOT\(ISBLANK\(Email\)\)\)<\/code>/);
  assert.ok(text(second).includes('Stops the rule: Queues are not supported as assignees yet.'), text(second));
  assert.doesNotMatch(text(second), /Notification email stored/);
  // The rule's own findings (entry 0) sit above the entries.
  const above = html.slice(0, html.indexOf('data-entry="'));
  assert.match(text(above), /Warning: Another rule is active\./);
  assert.doesNotMatch(text(second), /Another rule is active/);
  assert.match(footer(html), />Close<\/button>/, 'the footer offers Close');
});

test('Activate is disabled with the reasons as its description when the rule cannot run, and enabled when it can', async () => {
  const refused = new AssignmentRuleDetailState(t, fakeApi());
  await refused.load(ruleId);
  let html = await renderDetail(refused);
  const button = /<button\b([^>]*)>Activate<\/button>/.exec(footer(html))?.[1];
  assert.ok(button, 'the footer has Activate');
  assert.match(button, /\sdisabled(?:[\s=>]|$)/);
  const described = /aria-describedby="([^"]+)"/.exec(button)?.[1];
  assert.ok(described);
  const target = [...html.matchAll(new RegExp(`\\sid="${escape(described)}"[^>]*>([\\s\\S]*?)</p>`, 'g'))];
  assert.equal(target.length, 1);
  assert.equal(text(target[0]![1]!), 'Can’t be activated. Reasons: 1. Queues are not supported as assignees yet.');
  const allowed = new AssignmentRuleDetailState(t, fakeApi({ get: async () => running() }));
  await allowed.load(ruleId);
  html = await renderDetail(allowed);
  const enabled = /<button\b([^>]*)>Activate<\/button>/.exec(footer(html))?.[1];
  assert.ok(enabled !== undefined, 'the footer has Activate');
  assert.doesNotMatch(enabled, /\sdisabled(?:[\s=>]|$)/);
  assert.doesNotMatch(enabled, /aria-describedby/);
  assert.match(text(html), /Can run/);
});

test('a successful activation posts to activate and shows the returned rule', async () => {
  const seen: string[] = [];
  const api = assignmentRulesApi(async (path, method = 'GET') => {
    seen.push(`${method} ${path}`);
    return path.endsWith('/activate') ? running({ active: true }) : running();
  });
  const state = new AssignmentRuleDetailState(t, api);
  await state.load(ruleId);
  assert.equal(await state.activate(), true);
  assert.deepEqual(seen, [`GET candidate/assignmentRules/${ruleId}`, `POST candidate/assignmentRules/${ruleId}/activate`]);
  assert.equal(state.rule?.active, true);
  assert.equal(state.busy, false);
  const html = await renderDetail(state);
  assert.match(text(html), /Name Web leads Active Yes/);
  assert.match(footer(html), />Deactivate<\/button>/);
  assert.doesNotMatch(footer(html), />Activate<\/button>/);
});

test('a refused activation (409) shows its reasons in an alert and leaves the rule inactive', async () => {
  const report = { runs: false, reasons: [finding(2, 'Queues are not supported as assignees yet.')], warnings: [] };
  globalThis.fetch = async (input, init) => {
    const url = String(input);
    if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: {} });
    if (url.endsWith('/session/logout')) return new Response(null, { status: 204 });
    if (init?.method === 'POST') return Response.json({ errorCode: 'ASSIGNMENT_RULE_NOT_SUPPORTED', message: 'This assignment rule can’t be activated', report }, { status: 409 });
    return Response.json(running());
  };
  await bootstrap();
  const state = new AssignmentRuleDetailState(t);
  await state.load(ruleId);
  assert.equal(await state.activate(), false);
  assert.deepEqual(state.refusal, report);
  assert.equal(state.actionError, '');
  assert.equal(state.rule?.active, false);
  const html = await renderDetail(state);
  const alert = /<div\b[^>]*role="alert"[^>]*>([\s\S]*?)<\/ul>\s*<\/div>/.exec(html)?.[1];
  assert.ok(alert, 'the report is in an alert');
  assert.equal(text(alert + '</ul>'), 'The rule was not activated. Reasons: 1. Entry 2 Queues are not supported as assignees yet.');
});

test('another failed action shows the request error in the modal, not a report', async () => {
  const state = new AssignmentRuleDetailState(t, fakeApi({ get: async () => running(), activate: async () => { throw new ApiError(503, 'SERVER_UNAVAILABLE'); } }));
  await state.load(ruleId);
  assert.equal(await state.activate(), false);
  assert.ok(state.actionError);
  assert.equal(state.refusal, null);
  assert.equal(state.rule?.active, false);
  const html = await renderDetail(state);
  assert.match(html, /<p\b[^>]*role="alert"[^>]*class="p-error"/);
});

test('Deactivate shows only for the active rule and posts to deactivate', async () => {
  const inactive = new AssignmentRuleDetailState(t, fakeApi({ get: async () => running() }));
  await inactive.load(ruleId);
  assert.doesNotMatch(await renderDetail(inactive), /Deactivate/);
  const seen: string[] = [];
  const api = assignmentRulesApi(async (path, method = 'GET') => { seen.push(`${method} ${path}`); return running({ active: !path.endsWith('/deactivate') }); });
  const active = new AssignmentRuleDetailState(t, api);
  await active.load(ruleId);
  const html = await renderDetail(active);
  assert.match(footer(html), />Deactivate<\/button>/);
  assert.doesNotMatch(footer(html), />Activate<\/button>/);
  assert.equal(await active.deactivate(), true);
  assert.equal(seen.at(-1), `POST candidate/assignmentRules/${ruleId}/deactivate`);
  assert.equal(active.rule?.active, false);
});

test('an assignment rule opens as a full-page detail over the list, its fallback page', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  assert.deepEqual(router.resolve(`/setup/assignment-rules/${ruleId}`).meta, { modal: 'full', kind: 'detail' });
  assert.deepEqual(router.resolve(`/setup/assignment-rules/${ruleId}`).params, { id: ruleId });
  assert.deepEqual(router.resolve('/setup/assignment-rules').meta, {});
  assert.notEqual(router.resolve('/setup/assignment-rules').name, 'not-found');
  const route = (path: string) => ({ path, fullPath: path, params: { id: 'X' }, query: {}, meta: { modal: 'full', kind: 'detail' } });
  assert.deepEqual(fallbackLayers(route(`/setup/assignment-rules/${ruleId}`) as never), { page: '/setup/assignment-rules' });
});

test('the detail modal ignores an outside click and closes from Escape, the X and the footer Close', async (ctx: TestContext) => {
  const server = await startServer(ctx);
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const { appRoutes } = await server.ssrLoadModule('/src/app/routes.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as unknown, replaceState(state: unknown) { this.state = state; } } });
  const page = '/setup/assignment-rules', modal = `${page}/${ruleId}`;
  await router.push(page); await router.push(modal);
  const state = new AssignmentRuleDetailState(t, fakeApi());
  await state.load(ruleId);
  const { root } = await mountSfc('/src/setup/AssignmentRuleDetail.vue', { id: ruleId, state }, ctx, server, app => app.use(router));
  const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r)); };
  const dialog = root.find('dialog')[0]!;
  assert.equal(dialog.open, true);
  await dialog.props.onClick?.({ target: dialog }); await settle();
  assert.equal(dialog.open, true, 'the backdrop does not close it');
  assert.equal(router.currentRoute.value.fullPath, modal);
  await dialog.props.onCancel({ preventDefault() {} }); await settle();
  assert.equal(router.currentRoute.value.fullPath, page, 'Escape closes to the list');
  await router.push(modal);
  const x = dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  await x.props.onClick(); await settle();
  assert.equal(router.currentRoute.value.fullPath, page, 'the X closes to the list');
  await router.push(modal);
  const close = dialog.find('footer')[0]!.find('button').find(b => b.text === 'action.close')!;
  await close.props.onClick(); await settle();
  assert.equal(router.currentRoute.value.fullPath, page, 'the footer Close closes to the list');
});
