import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';

test('list live regions describe loaded rows and the active sort', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t11-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: View } = await server.ssrLoadModule('/src/records/ObjectListView.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    const { ObjectListState } = await server.ssrLoadModule('/src/records/list-state.ts');
    const state = Object.assign(new ObjectListState(), { object: 'Thing__c', rows: [{ Id: '001', Name: 'Sample' }], columns: [{ name: 'Name', label: 'Display name', nameField: true }], sort: 'Name', direction: 'ASC', loading: false });
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const render = async () => renderToString(createSSRApp({ render: () => h(View, { state }) }).use(router).use(i18n));
    let html = await render();
    assert.match(html, /role="status"[^>]*>[^<]*1 records loaded/);
    assert.match(html, /role="status"[^>]*>[^<]*Sorted by Display name, ascending/);
    state.direction = 'DESC'; state.rows.push({ Id: '002', Name: 'More' });
    html = await render();
    assert.match(html, /2 records loaded/); assert.match(html, /Sorted by Display name, descending/);
  } finally { await server.close(); }
});
test('machine-readable form values stay LTR without changing text-field direction', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t11-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Input } = await server.ssrLoadModule('/src/records/FieldInput.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    for (const type of ['email', 'url', 'phone', 'double', 'reference', 'string']) {
      const app = createSSRApp({ render: () => h(Input, { field: { name: 'Test', type, nillable: true }, label: 'Test', modelValue: '', disabled: false, readonly: false, creating: true, display: '', locale: 'he-IL', currency: 'USD', lookupOptions: [] }) }).use(i18n);
      const html = await renderToString(app);
      if (type === 'string') assert.doesNotMatch(html, /<input[^>]*dir="ltr"/);
      else assert.match(html, /<input[^>]*dir="ltr"/);
    }
  } finally { await server.close(); }
});

test('record values isolate IDs, numbers and addresses left-to-right', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t11-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Value } = await server.ssrLoadModule('/src/records/FieldValue.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    for (const type of ['id', 'currency', 'double', 'email', 'phone', 'url']) {
      const app = createSSRApp({ render: () => h(Value, { object: 'Thing__c', record: { Test: type === 'currency' || type === 'double' ? '12.50' : 'sample' }, field: { name: 'Test', type }, currency: 'USD' }) }).use(router).use(i18n);
      assert.match(await renderToString(app), /<bdi dir="ltr">/);
    }
  } finally { await server.close(); }
});
