import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
test('write denial banners and related row announcements use all five catalogs', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-messages-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: View } = await server.ssrLoadModule('/src/records/RecordView.vue');
    const { default: Related } = await server.ssrLoadModule('/src/records/RelatedTable.vue');
    const { i18n, t } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: {} }] }); await router.push('/');
    const english = JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8'));
    i18n.global.setLocaleMessage('en_US', { ...english });
    for (const code of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      for (const key of ['record.editDenied', 'record.deleteDenied']) { assert.ok(messages[key]); assert.equal(t(key), messages[key]); }
      const state = { object: 'Thing__c', record: {}, sections: [], related: [], stored: [], error: 'record.deleteDenied' };
      let app = createSSRApp({ render: () => h(View, { state }) }); app.use(router).use(i18n);
      let html = await renderToString(app);
      assert.ok(html.includes(messages['record.deleteDenied'].replaceAll("'", '&#39;'))); assert.doesNotMatch(html, /INSUFFICIENT_ACCESS_OR_READONLY|record.deleteDenied/);
      app = createSSRApp({ render: () => h(Related, { state: { rows: [], columns: [], loading: false } }) }); app.use(router).use(i18n);
      html = await renderToString(app);
      assert.ok(html.includes((messages['a11y.rowsLoaded'] ?? english['a11y.rowsLoaded']).replace('{count}', '0')), `${code}: ${html}`);
    }
  } finally { await server.close(); }
});
