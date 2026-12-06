import test from 'node:test';
import assert from 'node:assert/strict';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
test('a related row without a name column links to its record in every language', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: join(tmpdir(), 'p39-related-cache'), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Related } = await server.ssrLoadModule('/src/records/RelatedTable.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const price = { name: 'UnitPrice', label: 'List Price', type: 'currency', precision: 18, scale: 2 };
    const render = (description: object, column: object = price, sobject = 'PricebookEntry') => {
      const state = { rows: [{ Id: '01u000000000001AAA', UnitPrice: 10, Name: 'Desk' }], columns: [column], related: { sobject, label: 'Price Book Entries' }, description, currency: 'USD', loading: false, error: '' };
      const app = createSSRApp({ render: () => h(Related, { state }) }); app.use(router).use(i18n); return renderToString(app);
    };
    for (const code of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      assert.ok(messages['lineItem.priceHint'], code); assert.ok(messages['record.open'], code);
      const html = await render({ updateable: true });
      assert.match(html, new RegExp(`<a href="/r/PricebookEntry/01u000000000001AAA"[^>]*>${messages['record.open']}</a>`), code);
      assert.equal(html.match(/<th /g)?.length, 2);
    }
    for (const object of ['CampaignMember', 'CampaignMemberStatus']) {
      const html = await render({}, { name: 'Status', type: 'string' }, object);
      assert.ok(html.includes(`href="/r/${object}/01u000000000001AAA"`));
    }
    // Rows that can't be changed, such as history, get no link. A name column has its own.
    assert.doesNotMatch(await render({}), /<a /);
    const named = await render({ updateable: true }, { name: 'Name', type: 'string', nameField: true });
    assert.equal(named.match(/<a /g)?.length, 1); assert.match(named, /Desk/); assert.equal(named.match(/<th /g)?.length, 1);
  } finally { await server.close(); }
});
