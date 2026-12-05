import test from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';

// Missing nested rendering, totals, or value formatting must break this fixture.
test('report table renders two-level groups, server totals, blank last, safe cells and notices', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Table } = await server.ssrLoadModule('/src/analytics/ReportTable.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    const leaf = { key: ['West', 'New'], label: ['West', 'New'], count: 1, measures: ['9007199254740993.12'], groups: [], rows: [[{ id: '001', name: '<Customer>' }, 'Qualified', null]] };
    const result = {
      columns: [{ path: 'AccountId', label: 'Account', type: 'reference' }, { path: 'Stage', label: 'Stage', type: 'picklist' }, { path: 'Amount', label: 'Amount', type: 'currency' }],
      hiddenColumns: ['Secret'], truncated: true, groupings: [{ path: 'Region', order: 'ASC' }, { path: 'Stage', order: 'ASC' }],
      rows: [], groups: [{ ...leaf, key: ['West'], label: ['West'], count: 2, groups: [leaf], rows: [] }, { ...leaf, key: [''], label: ['(blank)'], groups: [], rows: [] }],
      total: { count: 3, measures: ['9007199254740999.99'] },
    };
    const app = createSSRApp({ render: () => h(Table, { result, measures: [{ path: 'Amount', function: 'SUM' }], locale: 'en-US', currency: 'USD' }) }); app.use(i18n);
    const html = await renderToString(app);
    assert.match(html, /West/); assert.match(html, /New/);
    assert.ok(html.indexOf('West') < html.indexOf('(blank)'));
    assert.match(html, /Subtotal/); assert.match(html, /Grand total/);
    assert.match(html, /9,007,199,254,740,993\.12/); assert.match(html, /9,007,199,254,740,999\.99/);
    assert.match(html, /&lt;Customer&gt;/); assert.doesNotMatch(html, /\[object Object\]/);
    assert.match(html, /Qualified/); assert.match(html, /—/);
    assert.match(html, /Some columns are hidden/); assert.match(html, /Detail rows are truncated/);
    assert.match(html, /aria-expanded="true"/); assert.match(html, /<button/);
  } finally { await server.close(); }
});
