import test from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';

test('lists label folders and search, hide forbidden report edits, and link dashboards with permission-gated creation', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: List } = await server.ssrLoadModule('/src/analytics/AnalyticsList.vue');
    const { AnalyticsListState } = await server.ssrLoadModule('/src/analytics/state.ts');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/analytics/reports');
    const state = new AnalyticsListState('reports');
    state.rows = [
      { id: 'editable', label: '<My report>', folder: 'Private', ownedByMe: true, canEdit: true, lastModifiedDate: '2026-12-04T12:00:00Z' },
      { id: 'shared', label: 'Shared report', folder: 'Public', ownedByMe: false, canEdit: false, lastModifiedDate: '2026-12-04T12:00:00Z' },
    ];
    async function render(kind = 'reports') {
      const app = createSSRApp({ render: () => h(List, { kind, state }) }); app.use(router).use(i18n); return renderToString(app);
    }
    let html = await render();
    assert.match(html, /Search by name/); assert.match(html, /<option value=""[^>]*>All/);
    assert.match(html, /href="\/analytics\/reports\/new"/);
    assert.match(html, /href="\/analytics\/reports\/editable\/edit"/);
    assert.doesNotMatch(html, /href="\/analytics\/reports\/shared\/edit"/);
    assert.match(html, /href="\/analytics\/reports\/shared"/); assert.match(html, /&lt;My report&gt;/);
    assert.match(html, /Private/); assert.match(html, /Public/);
    html = await render('dashboards'); assert.match(html, /href="\/analytics\/dashboards\/shared"/); assert.doesNotMatch(html, /href="\/analytics\/dashboards\/new"/);
    state.canCreateDashboard = true; html = await render('dashboards'); assert.match(html, /href="\/analytics\/dashboards\/new"/);
    assert.doesNotMatch(html, /href="\/analytics\/dashboards\/shared\/edit"/);
    state.rows = []; state.loading = true;
    html = await render(); assert.match(html, /Loading…/); assert.doesNotMatch(html, /No results/);
    state.loading = false; state.error = 'INSUFFICIENT_ACCESS';
    html = await render(); assert.match(html, /role="alert"/); assert.match(html, /Try again/); assert.doesNotMatch(html, /No results/);
    state.error = ''; html = await render(); assert.match(html, /No results/);
  } finally { await server.close(); }
});
