import test from 'node:test';
import assert from 'node:assert/strict';
import { DashboardEditorState, DashboardState } from '../src/analytics/dashboard-state.ts';
import { BuilderState } from '../src/analytics/builder-state.ts';
import { ApiError } from '../src/api.ts';
const perms = { runReports: true, createCustomizeReports: true, createCustomizeDashboards: true, manageReportsInPubFolders: true, manageDashbdsInPubFolders: true };
test('editor caps components at 12 and supports removal and keyboard reorder', () => {
  const s = new DashboardEditorState();
  for (let i = 0; i < 15; i++) s.add();
  assert.equal(s.components.length, 12); assert.equal(s.canAdd, false);
  s.components[0]!.title = 'First'; s.move(0, 1); assert.equal(s.components[1]!.title, 'First');
  s.remove(1); assert.equal(s.components.length, 11); assert.equal(s.canAdd, true);
  assert.equal(s.components[0]!.measure, -1);
});
test('folder permission comes from explicit grants even with no reports', async () => {
  for (const create of [false, true]) for (const manage of [false, true]) {
    const calls: string[] = [];
    const request = async (path: string) => { calls.push(path); return path.endsWith('/permissions') ? { ...perms, createCustomizeReports: create, manageReportsInPubFolders: manage, createCustomizeDashboards: create, manageDashbdsInPubFolders: manage } : []; };
    const builder = new BuilderState(request); await builder.load(); assert.equal(builder.canUsePublic, create && manage); assert.ok(!calls.includes('candidate/reports')); builder.cancel();
    const editor = new DashboardEditorState(request); await editor.load(); assert.equal(editor.canUsePublic, create && manage); assert.equal(editor.canCreate, create);
  }
});
test('dashboard refresh clears old data, preserves API errors and ignores stale routes', async () => {
  let finish: (v: unknown) => void = () => {};
  const s = new DashboardState(async path => path.endsWith('/run') ? new Promise(resolve => { finish = resolve; }) : { id: path, components: [] }, async () => 'USD');
  const old = s.load('old'); await new Promise<void>(resolve => setImmediate(resolve)); s.cancel(); finish({ ranAt: 'old', components: [] }); await old; assert.equal(s.result, null);
  const e = new ApiError(403, 'INSUFFICIENT_ACCESS'); e.message = 'Access denied by server';
  const bad = new DashboardEditorState(async () => { throw e; }); await bad.load(); assert.equal(bad.error, e.message);
});
test('dashboard components render exact values, placeholders, links and RTL accessible SVG', async () => {
  const { createServer } = await import('vite'); const { fileURLToPath } = await import('node:url');
  const { createSSRApp, h } = await import('vue'); const { renderToString } = await import('vue/server-renderer');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const render = async (name: string, props: any) => { const { default: component } = await server.ssrLoadModule(`/src/analytics/${name}.vue`); const app = createSSRApp({ render: () => h(component, props) }); app.use(i18n).use(router); return renderToString(app); };
    assert.match(await render('MetricCard', { value: '0', locale: 'en-US', type: 'int' }), />0</);
    assert.match(await render('MetricCard', { value: null, locale: 'en-US', type: 'double' }), /—/);
    assert.match(await render('MetricCard', { value: '9007199254740993.12', locale: 'en-US', type: 'currency', currency: 'USD' }), /9,007,199,254,740,993.12/);
    const statuses = ['noAccess', 'deleted', 'error', 'ok', 'error'];
    const state = new DashboardState(); state.dashboard = { id: 'd', label: 'Dashboard', canEdit: true, components: statuses.map((status, index) => ({ type: 'Metric', title: `${status} ${index}`, reportId: 'r/1', measure: -1 })) } as any;
    state.result = { ranAt: '2026-12-04T12:00:00Z', components: statuses.map((status, index) => ({ status, value: status === 'ok' ? '7' : null, rows: [], more: 0, ...(index < 3 ? { error: { message: `Server ${status}`, errorCode: 'FAIL' } } : {}) })) } as any;
    const { readFile } = await import('node:fs/promises');
    const editor = new DashboardEditorState(); editor.canCreate = true;
    editor.reports = [{ id: 'r', label: 'Report', definition: { format: 'Summary', object: 'Opportunity', measures: [{ path: 'Amount', function: 'SUM' }] } }] as any;
    editor.fieldsByObject = { Opportunity: [{ path: 'Amount', label: 'Revenue', type: 'currency' }] } as any;
    for (let i = 0; i < 12; i++) editor.add(); editor.components[0]!.reportId = 'r';
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const catalog = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...catalog }); i18n.global.locale.value = code;
      const dashboard = await render('DashboardView', { id: 'd', state });
      const cards = [...dashboard.matchAll(/<article\b[^>]*>([\s\S]*?)<\/article>/g)].map(match => match[1]!);
      assert.equal(cards.length, 5);
      assert.ok(cards[0]!.includes(catalog['analytics.noAccess']), `${code}: localized noAccess`);
      assert.ok(cards[1]!.includes(catalog['analytics.deleted']), `${code}: localized deleted`);
      assert.ok(!dashboard.includes('Server noAccess')); assert.ok(!dashboard.includes('Server deleted'));
      assert.ok(cards[2]!.includes('Server error'), `${code}: server error retained`);
      assert.match(cards[3]!, />7</, `${code}: successful metric survives neighboring errors`);
      assert.ok(cards[4]!.includes(catalog['analytics.componentError']), `${code}: missing error message fallback`);
      assert.ok(dashboard.includes('/analytics/reports/r%2F1'));
      const editing = await render('DashboardEditor', { state: editor });
      assert.ok(editing.includes('Revenue')); assert.ok(!editing.includes('value="Public"'));
      const add = [...editing.matchAll(/<button\b([^>]*)>([\s\S]*?)<\/button>/g)].find(b => b[2]!.trim() === catalog['analytics.addComponent']);
      assert.ok(add, `${code}: ${editing.slice(-900)}`); assert.match(add[1]!, /disabled/); assert.ok(!editing.includes('analytics.'));
      const table = await render('TableCard', { rows: [{ label: 'Group', value: '0' }], more: 2, locale: 'en-US' });
      assert.ok(table.includes('Group')); assert.ok(table.includes('>0<')); assert.ok(!table.includes('analytics.'));
    }
    editor.canUsePublic = true; assert.ok((await render('DashboardEditor', { state: editor })).includes('value="Public"'));
    const svg = await render('BarChart', { rows: [{ label: 'A', value: '10' }], locale: 'en-US', rtl: true }); assert.ok(svg.includes('role="img"')); assert.ok(svg.includes('A')); assert.ok(svg.includes('10'));
  } finally { await server.close(); }
});

test('dashboard routes use view and editor components', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const dashboard = {}, dashboardEditor = {};
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ dashboard, dashboardEditor }) });
  for (const [path, component] of [['/analytics/dashboards/new', dashboardEditor], ['/analytics/dashboards/d/edit', dashboardEditor], ['/analytics/dashboards/d', dashboard]] as const) assert.equal(router.resolve(path).matched.at(-1)?.components?.default, component);
});
test('editor creates and patches dashboard definitions, preserves server errors, ignores late saves', async () => {
  const calls: any[] = [];
  const s = new DashboardEditorState(async (path, method, body) => { calls.push([path, method, body]); return { id: 'new' }; });
  s.canCreate = true; s.label = 'Dashboard'; s.developerName = 'Dashboard'; s.add(); s.components[0]!.reportId = 'r';
  assert.equal(await s.save(), 'new'); assert.equal(calls[0][0], 'candidate/dashboards'); assert.equal(calls[0][1], 'POST'); assert.equal(calls[0][2].components[0].measure, -1);
  s.id = 'd/1'; s.canEdit = true; assert.equal(await s.save(), 'd/1'); assert.equal(calls[1][0], 'candidate/dashboards/d%2F1'); assert.equal(calls[1][1], 'PATCH');
  const e = new ApiError(400, 'INVALID'); e.message = 'Invalid dashboard measure';
  const bad = new DashboardEditorState(async () => { throw e; }); Object.assign(bad, { canCreate: true, label: 'D', developerName: 'D', components: s.components });
  assert.equal(await bad.save(), null); assert.equal(bad.error, e.message);
  let finish: (v: unknown) => void = () => {};
  const late = new DashboardEditorState(async () => new Promise(resolve => { finish = resolve; })); Object.assign(late, { canCreate: true, label: 'D', developerName: 'D', components: s.components });
  const saving = late.save(); late.cancel(); finish({ id: 'stale' }); assert.equal(await saving, null);
});

test('dashboard list creation follows the permission route with empty folders', async () => {
  const { AnalyticsListState } = await import('../src/analytics/state.ts');
  for (const allowed of [false, true]) {
    const state = new AnalyticsListState('dashboards', async path => path.endsWith('/permissions') ? { ...perms, createCustomizeDashboards: allowed } : []);
    await state.load(); assert.equal(state.canCreateDashboard, allowed); assert.deepEqual(state.rows, []);
  }
});
test('dashboard run resolves field formatting, refreshes on every load and survives unavailable metadata', async () => {
  let runs = 0;
  const component = { type: 'Metric', reportId: 'r', measure: 0 } as const;
  const state = new DashboardState(async (path, method) => {
    if (path.endsWith('/run')) { assert.equal(method, 'POST'); runs++; return { ranAt: String(runs), components: [{ status: 'ok', value: '9007199254740993.12', rows: [], more: 0 }] }; }
    if (path.startsWith('candidate/dashboards')) return { id: 'd', components: [component] };
    if (path.includes('/fields?')) return [{ path: 'Amount', type: 'currency' }];
    return { definition: { object: 'Opportunity', measures: [{ path: 'Amount', function: 'SUM' }] } };
  }, async () => 'EUR');
  await state.load('d'); assert.equal(state.type(component), 'currency'); assert.equal(state.currency, 'EUR');
  await state.load('d'); assert.equal(runs, 2); assert.equal(state.result?.ranAt, '2');
  const unavailable = new DashboardState(async path => {
    if (path.endsWith('/run')) return { ranAt: 'now', components: [{ status: 'deleted', value: null, rows: [], more: 0 }] };
    if (path.startsWith('candidate/dashboards')) return { components: [component] };
    throw new Error('source unavailable');
  }, async () => 'USD');
  await unavailable.load('d'); assert.equal(unavailable.result?.components[0]?.status, 'deleted'); assert.equal(unavailable.error, '');
});

test('editor keeps readable object labels when another source object is unreadable', async () => {
  const state = new DashboardEditorState(async path => {
    if (path.endsWith('/permissions')) return perms;
    if (path === 'candidate/reports') return [
      { id: 'a', definition: { object: 'Account' } },
      { id: 'o', definition: { object: 'Opportunity' } },
    ];
    if (path.endsWith('object=Account')) throw new ApiError(404, 'NOT_FOUND');
    return [{ path: 'Amount', label: 'Revenue', type: 'currency' }];
  });
  await state.load();
  assert.equal(state.error, '');
  assert.deepEqual(state.fieldsByObject.Account, []);
  assert.equal(state.measureLabel(state.reports[1]!, 'Amount'), 'Revenue');
});
