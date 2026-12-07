import { createPinia } from 'pinia';
import test from 'node:test';
import assert from 'node:assert/strict';
import { BuilderState, granularities } from '../src/analytics/builder-state.ts';
import type { Report, ReportField } from '../src/analytics/api.ts';
const field = (path = 'Name', type = 'string'): ReportField => ({ path, label: path, type, children: false, groupable: true, aggregatable: type === 'currency' ? ['SUM', 'AVG'] : [] });
const report = (): Report => ({ id: 'r/1', developerName: 'Saved', label: 'Saved', description: '', folder: 'Public', ownedByMe: false, canEdit: true, lastModifiedDate: '', lastRunDate: null, hiddenPaths: ['Secret'], definition: { object: 'Account', format: 'Summary', columns: ['Name', 'Secret'], scope: 'Everything', filters: [{ field: 'Secret', operation: 'equals', value: '' }], groupings: [{ path: 'Secret', order: 'DESC' }], measures: [{ path: 'Secret', function: 'MAX' }], sortPath: 'Secret', sortDirection: 'DESC' } });

test('builder enforces limits and keeps one column; Tabular clears groups and details', () => {
  const s = new BuilderState(); s.fields = [field(), field('Amount', 'currency')];
  for (let i = 0; i < 35; i++) s.addColumn('Name');
  assert.equal(s.definition.columns.length, 30); assert.equal(s.canAddColumn, false);
  for (let i = 0; i < 15; i++) s.addFilter('Name');
  assert.equal(s.definition.filters?.length, 10); assert.equal(s.canAddFilter, false);
  for (let i = 0; i < 8; i++) s.addMeasure('Amount');
  assert.equal(s.definition.measures?.length, 5); assert.equal(s.canAddMeasure, false);
  s.setFormat('Summary'); for (let i = 0; i < 4; i++) s.addGrouping('Name');
  assert.equal(s.definition.groupings?.length, 2); assert.equal(s.canAddGrouping, false);
  s.setFormat('Tabular'); assert.deepEqual(s.definition.groupings, []); assert.equal(s.definition.showDetails, false);
  while (s.definition.columns.length > 1) s.removeColumn(0);
  s.removeColumn(0); assert.equal(s.definition.columns.length, 1);
  assert.deepEqual(granularities(field('D', 'date')), ['Day', 'Month', 'Quarter', 'Year']);
  assert.deepEqual(granularities(field('D', 'datetime')), ['Day', 'Month', 'Quarter', 'Year']);
  assert.deepEqual(granularities(field()), []);
});

test('preview waits 300 ms, coalesces edits, sends a definition and rejects stale replies', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls: unknown[] = []; const finish: ((v: unknown) => void)[] = [];
  const s = new BuilderState(async (path, method, body) => { calls.push([path, method, body]); return new Promise(resolve => finish.push(resolve)); });
  s.definition.object = 'Account'; s.definition.columns = ['Name'];
  s.schedulePreview(); t.mock.timers.tick(299); assert.equal(calls.length, 0);
  s.schedulePreview(); t.mock.timers.tick(299); assert.equal(calls.length, 0);
  t.mock.timers.tick(1); assert.equal(calls.length, 1);
  assert.deepEqual(calls[0], ['candidate/reports/run', 'POST', s.writeDefinition()]);
  s.schedulePreview(); finish[0]!({ total: { count: 99 } }); await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(s.result, null);
  t.mock.timers.tick(300); finish[1]!({ total: { count: 2 } }); await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(s.result?.total.count, 2);
  s.schedulePreview(); s.cancel(); t.mock.timers.tick(300); assert.equal(calls.length, 2);
});

test('hidden parts stay read only, retain redacted values and round-trip on PATCH', async () => {
  const original = report(); let saved: any;
  const s = new BuilderState(async (path, method, body) => {
    if (method === 'PATCH') { saved = { path, body }; return undefined; }
    if (path === 'candidate/analytics/permissions') return { createCustomizeReports: true, manageReportsInPubFolders: true };
    if (path.includes('/fields?')) return [field()];
    if (path === 'candidate/reports') return [original];
    return original;
  });
  await s.load('r/1'); assert.equal(s.definition.showDetails, true); assert.equal(s.canUsePublic, true);
  s.removeColumn(1); s.moveColumn(1, -1); s.removePart('filters', 0); s.removePart('groupings', 0); s.removePart('measures', 0);
  s.setFormat('Tabular'); assert.equal(s.definition.format, 'Summary');
  s.label = 'Edited'; await s.save();
  assert.equal(saved.path, 'candidate/reports/r%2F1');
  assert.deepEqual(saved.body.definition.columns, original.definition.columns);
  for (const key of ['filters', 'groupings', 'measures', 'sortPath', 'sortDirection'] as const) assert.deepEqual(saved.body.definition[key], original.definition[key]);
  assert.equal(saved.body.label, 'Edited'); assert.equal(s.isHidden('Secret'), true);
  assert.equal(original.label, 'Saved'); s.cancel();
});

test('new saves POST with folder and explicit showDetails; Public is controlled by explicit permissions', async () => {
  const calls: any[] = [];
  const s = new BuilderState(async (path, method, body) => { calls.push([path, method, body]); return method === 'POST' ? { id: 'new' } : []; });
  s.fields = [field()]; s.definition.object = 'Account'; s.addColumn('Name'); s.label = 'New'; s.developerName = 'New';
  assert.equal(s.canUsePublic, false); assert.equal(await s.save(true), 'new');
  assert.equal(calls[0][0], 'candidate/reports'); assert.equal(calls[0][1], 'POST');
  assert.equal(calls[0][2].folder, 'Private'); assert.equal(calls[0][2].definition.showDetails, false);
  s.cancel();
});

test('reordering columns is keyboard-compatible and hidden neighbors stay fixed', () => {
  const s = new BuilderState(); s.fields = [field('A'), field('B')]; s.definition.columns = ['A', 'B'];
  s.moveColumn(1, -1); assert.deepEqual(s.definition.columns, ['B', 'A']);
  s.moveColumn(0, -1); assert.deepEqual(s.definition.columns, ['B', 'A']);
});

test('builder renders limit buttons, locked hidden entries, date choices and all catalogs', async () => {
  const { createServer } = await import('vite'); const { fileURLToPath } = await import('node:url');
  const { createSSRApp, h } = await import('vue'); const { renderToString } = await import('vue/server-renderer');
  const { readFile } = await import('node:fs/promises');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push('/');
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Builder } = await server.ssrLoadModule('/src/analytics/ReportBuilder.vue');
    const { default: Grouping } = await server.ssrLoadModule('/src/analytics/GroupingRow.vue');
    const { default: FilterRow } = await server.ssrLoadModule('/src/records/FilterRow.vue');
    const { default: NavItem } = await server.ssrLoadModule('/src/app/NavItem.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const s = new BuilderState(); s.definition.object = 'Account'; s.fields = [field(), field('D', 'date'), field('Amount', 'currency')];
    s.definition.columns = Array(30).fill('Name'); s.definition.filters = Array(10).fill({ field: 'Name', operation: 'equals', value: '' });
    s.definition.format = 'Summary'; s.definition.groupings = Array(2).fill({ path: 'Name', order: 'ASC' }); s.definition.measures = Array(5).fill({ path: 'Amount', function: 'SUM' });
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      const render = async (component: any, props: any) => { const app = createSSRApp({ render: () => h(component, props) }); app.use(i18n); app.use(router); return renderToString(app); };
      const html = await render(Builder, { state: s });
      for (const key of ['addColumn', 'addFilter', 'addGrouping', 'addMeasure']) {
        const button = [...html.matchAll(/<button\b([^>]*)>([\s\S]*?)<\/button>/g)].find(b => b[2]!.trim() === messages[`analytics.${key}`]);
        assert.ok(button, `${code} ${key}`); assert.match(button[1]!, /disabled/);
      }
      assert.ok(!html.includes('analytics.')); assert.ok(html.includes(messages['analytics.moveUp']));
      for (const type of ['string', 'date']) {
        const row = await render(Grouping, { modelValue: { path: 'D', order: 'ASC', dateGranularity: 'Day' }, field: field('D', type), disabled: false });
        assert.equal(row.includes('value="Quarter"'), type === 'date');
      }
      const row = await render(FilterRow, { modelValue: { field: 'Account.Name', operation: 'equals', value: 'Acme' }, fields: [], selectedField: { name: 'Account.Name', label: 'Account name', type: 'string' }, index: 0, disabled: false });
      assert.ok(row.includes('Account name')); assert.ok(row.includes('Acme'));
    }
    const hidden = new BuilderState(async path => path.includes('/fields?') ? [field()] : path === 'candidate/reports' ? [] : report());
    await hidden.load('r/1');
    i18n.global.locale.value = 'en_US';
    const app = createSSRApp({ render: () => h(Builder, { state: hidden }) }); app.use(i18n); app.use(router);
    const html = await renderToString(app); assert.ok((html.match(/\(hidden field\)/g) ?? []).length >= 5); hidden.cancel();
    const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
    installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {}, replaceState() {} } });
    const { navigation, liveNavigation } = await import('../src/app/navigation.ts');
    const flatten = (items: any[]): any[] => items.flatMap(i => [i, ...flatten(i.children ?? [])]);
    const items = flatten(liveNavigation(navigation, [])).filter(i => i.key === 'analytics');
    for (const path of ['/analytics/reports/new', '/analytics/reports/r/edit', '/o/Account']) {
      await router.push(path);
      const navApp = createSSRApp({ render: () => h('ul', items.map(item => h(NavItem, { item }))) }); navApp.use(createPinia()).use(i18n).use(router);
      const navHTML = await renderToString(navApp);
      assert.equal((navHTML.match(/aria-current="page"/g) ?? []).length, path.startsWith('/analytics/') ? 1 : 0);
    }
  } finally { await server.close(); }
});

test('report API preserves server messages without changing list-view error handling', async () => {
  const { api, ApiError } = await import('../src/api.ts');
  const { bootstrap, signOut } = await import('../src/session.ts'); const original = globalThis.fetch;
  try {
    globalThis.fetch = async path => String(path) === '/candidate/session/token' ? Response.json({ accessToken: 'test', expiresIn: 300, user: { id: 'u' } })
      : Response.json([{ errorCode: 'FIELD_INTEGRITY_EXCEPTION', message: 'Invalid report column Amount' }], { status: 400 });
    await bootstrap();
    await assert.rejects(api('candidate/reports/run', 'POST', {}), e => e instanceof ApiError && e.message === 'Invalid report column Amount');
    await assert.rejects(api('candidate/dashboards/d/run', 'POST'), e => e instanceof ApiError && e.message === 'Invalid report column Amount');
    await assert.rejects(api('candidate/sobjects/Account/listviews'), e => e instanceof ApiError && e.message === 'FIELD_INTEGRITY_EXCEPTION');
  } finally { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; }
});


test('Save as uses new names and folder without changing the source report', async () => {
  let body: any;
  const s = new BuilderState(async (path, method, data) => {
    if (method === 'POST') { body = data; return { id: 'copy' }; }
    if (path === 'candidate/analytics/permissions') return { createCustomizeReports: true, manageReportsInPubFolders: true };
    if (path.includes('/fields?')) return [field()];
    return path === 'candidate/reports' ? [] : { ...report(), hiddenPaths: [] };
  });
  await s.load('r/1');
  assert.equal(await s.save(true, { label: 'Copy', developerName: 'Copy_API', folder: 'Private' }), 'copy');
  assert.equal(body.label, 'Copy'); assert.equal(body.developerName, 'Copy_API'); assert.equal(body.folder, 'Private');
  assert.equal(s.label, 'Saved'); assert.equal(s.folder, 'Public'); s.cancel();
});

test('save failures expose the report server message and failed previews clear previous results', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const { ApiError } = await import('../src/api.ts');
  const s = new BuilderState(async () => { const e = new ApiError(400, 'FIELD_INTEGRITY_EXCEPTION'); e.message = 'Invalid report grouping'; throw e; });
  s.label = 'Name'; s.developerName = 'Name'; s.definition.object = 'Account'; s.definition.columns = ['Name'];
  assert.equal(await s.save(), null); assert.equal(s.error, 'Invalid report grouping');
  s.result = { total: { count: 99 } } as any; s.schedulePreview(); assert.equal(s.result, null);
  t.mock.timers.tick(300); await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(s.previewError, 'Invalid report grouping'); assert.equal(s.previewing, false); s.cancel();
});

test('changing builder routes invalidates pending saves and resets busy state', async () => {
  let finish: (v: unknown) => void = () => {};
  const s = new BuilderState(async (path, method) => {
    if (method === 'PATCH') return new Promise(resolve => { finish = resolve; });
    if (path === 'candidate/analytics/permissions') return { createCustomizeReports: true, manageReportsInPubFolders: true };
    if (path.includes('/fields?')) return [field()];
    return path === 'candidate/reports' ? [] : { ...report(), id: path, hiddenPaths: [] };
  });
  await s.load('old'); const saving = s.save(); assert.equal(s.saving, true);
  await s.load('new'); assert.equal(s.saving, false);
  finish(undefined); assert.equal(await saving, null); assert.equal(s.id, 'candidate/reports/new'); s.cancel();
});

test('definition writes normalize absent sorts and default a selected column to ASC', () => {
  const state = new BuilderState();
  assert.equal(state.definition.sortDirection, '');
  assert.equal(state.writeDefinition().sortPath, '');
  assert.equal(state.writeDefinition().sortDirection, '');
  state.definition.sortPath = 'Name';
  assert.equal(state.writeDefinition().sortDirection, 'ASC');
  state.definition.sortDirection = 'DESC';
  assert.equal(state.writeDefinition().sortDirection, 'DESC');
  state.definition.sortPath = '';
  assert.equal(state.writeDefinition().sortDirection, '');
});

test('dirty is false after load, true after an edit and false after a successful save', async () => {
  const original = report();
  const s = new BuilderState(async (path, method) => {
    if (method === 'PATCH') return undefined;
    if (path === 'candidate/analytics/permissions') return { createCustomizeReports: true, manageReportsInPubFolders: true };
    if (path.includes('/fields?')) return [field(), field('Amount', 'currency')];
    return original;
  });
  const loading = s.load('r/1'); assert.equal(s.dirty, false, 'not dirty before the first load completes');
  await loading; assert.equal(s.dirty, false);
  s.addColumn('Amount'); assert.equal(s.dirty, true);
  assert.equal(await s.save(), 'r/1'); assert.equal(s.dirty, false);
  s.label = 'Other'; assert.equal(s.dirty, true);
  s.cancel();
});

test('Save as moves focus to the copy form\'s first field', async t => {
  const Vue = await import('vue');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const { BuilderState: State } = await server.ssrLoadModule('/src/analytics/builder-state.ts');
  const state = new State();
  state.fields = [field()]; state.label = 'Saved'; state.developerName = 'Saved';
  Object.assign(state.definition, { object: 'Account', format: 'Tabular', columns: ['Name'] });
  state.schedulePreview = () => {};
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push('/');
  const { root, focused } = await mountSfc('/src/analytics/ReportBuilder.vue', { state }, t, server, app => { app.use(router); });
  const saveAs = root.find('footer')[0]!.find('button').find(b => b.text === 'analytics.saveAs')!;
  saveAs.props.onClick(); await Vue.nextTick(); await Vue.nextTick();
  const first = root.find('form').at(-1)!.find('input')[0]!;
  assert.equal(focused(), first);
});
