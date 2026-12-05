import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createMemoryHistory, createRouter } from 'vue-router';
import { AnalyticsListState } from '../src/analytics/state.ts';
import { BuilderState } from '../src/analytics/builder-state.ts';
import { DashboardEditorState } from '../src/analytics/dashboard-state.ts';

test('each analytics editor select renders its visible catalog label as its accessible name', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, ws: false, watch: null } });
  try {
    const catalog = JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8'));
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', { ...catalog });
    i18n.global.locale.value = 'en_US';
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
    await router.push('/');
    const builder = new BuilderState();
    builder.fields = [{ path: 'CloseDate', label: 'Close date', type: 'date', aggregatable: [], groupable: true, children: false }];
    Object.assign(builder.definition, { object: 'Opportunity', format: 'Summary', groupings: [{ path: 'CloseDate', order: 'ASC' }], measures: [{ path: 'Amount', function: 'SUM' }] });
    const dashboard = new DashboardEditorState();
    dashboard.add();
    dashboard.components[0]!.type = 'BarChart';
    for (const [name, state, keys] of [
      ['AnalyticsList', new AnalyticsListState('reports'), ['folder']],
      ['ReportBuilder', builder, ['object', 'folder', 'format', 'scope', 'column', 'filter', 'listView.field', 'direction', 'granularity', 'grouping', 'listView.field', 'function', 'measure', 'sort', 'direction', 'folder']],
      ['DashboardEditor', dashboard, ['folder', 'componentType', 'report', 'measure', 'sort']],
    ] as const) {
      const { default: component } = await server.ssrLoadModule('/src/analytics/' + name + '.vue');
      const app = createSSRApp({ render: () => h(component, { state, kind: 'reports' }) }).use(router).use(i18n);
      // Include the Save as form's second Folder select in the rendered snapshot.
      app.mixin({ serverPrefetch() { if (this.$.type === component && name === 'ReportBuilder') this.$.setupState.copyOpen = true; } });
      const html = await renderToString(app);
      if (name === 'ReportBuilder') assert.match(html, /aria-label="Direction"[^>]*><option value="ASC"[^>]* selected/);
      const labels = [...html.matchAll(/<label\b[^>]*>\s*([^<]*?)\s*<select\b([^>]*)>/g)];
      const expected = keys.map(key => catalog[key.includes('.') ? key : 'analytics.' + key]);
      assert.deepEqual(labels.map(match => match[1]!.trim()), expected, name + ' visible labels');
      assert.deepEqual(labels.map(match => /\baria-label="([^"]*)"/.exec(match[2]!)?.[1]), expected, name + ' select names');
    }
  } finally { await server.close(); }
});
