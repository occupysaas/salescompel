import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { readFile } from 'node:fs/promises';
test('list view renders sorting, links, permission and localized loading, empty and safe errors', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t8-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: View } = await server.ssrLoadModule('/src/records/ObjectListView.vue');
    const { ObjectListState } = await server.ssrLoadModule('/src/records/list-state.ts');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    const state = new ObjectListState(); state.object = 'Thing__c';
    state.description = { labelPlural: 'Things', createable: true };
    state.columns = [{ name: 'Name', label: 'Name', nameField: true, type: 'string' }, { name: 'OwnerId', label: 'Owner', type: 'reference', relationshipName: 'Owner' }, { name: 'Notes', type: 'textarea', sortable: false }];
    state.sort = 'Name'; state.rows = [{ Id: '001', Name: 'Sample', Owner: { Name: 'Person', attributes: { url: '/services/data/v65.0/sobjects/User/005' } } }];
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/o/Thing__c');
    async function render() { const app = createSSRApp({ render: () => h(View, { state }) }); app.use(router).use(i18n); return renderToString(app); }
    let html = await render();
    assert.match(html, /aria-sort="ascending"/); assert.match(html, /href="\/r\/Thing__c\/001"/); assert.match(html, /href="\/r\/User\/005"/); assert.match(html, /href="\/o\/Thing__c\/new"/);
    state.views.supported = true;
    state.views.selected = { id: 'shared', builtin: null, ownedByMe: false, label: 'Shared', developerName: 'Shared', visibility: 'Everyone', filterScope: 'Everything', columns: ['Name'], filters: [], sortField: 'Name', sortDirection: 'ASC' };
    html = await render();
    assert.match(html, /<button[^>]*disabled[^>]*>Edit view<\/button>/);
    state.views.selected.builtin = 'Recent';
    html = await render();
    assert.match(html, /<button[^>]*>Edit columns<\/button>/);
    assert.doesNotMatch(html, /<button[^>]*disabled[^>]*>Edit columns<\/button>/);
    assert.doesNotMatch(html, /aria-sort=|Sorted by/);
    assert.doesNotMatch(html, /<th[^>]*>[\s\S]*?<button/);
    state.views.supported = false; state.views.selected = null;
    state.description.createable = false; state.rows = []; state.loading = true;
    html = await render(); assert.match(html, /Loading…/); assert.doesNotMatch(html, /\/new/);
    state.loading = false; html = await render(); assert.match(html, /No records/);
    state.error = 'INSUFFICIENT_ACCESS'; html = await render(); assert.match(html, /role="alert"/); assert.doesNotMatch(html, /INSUFFICIENT_ACCESS/); assert.match(html, /You don(&#39;|')t have access to this/); assert.doesNotMatch(html, /No records/);
  } finally { await server.close(); }
});
