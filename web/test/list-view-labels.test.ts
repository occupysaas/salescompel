import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';

test('list view selects have explicit labels independent of option text', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p42-labels-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Picker } = await server.ssrLoadModule('/src/records/ListViewPicker.vue');
    const { default: Editor } = await server.ssrLoadModule('/src/records/ListViewEditor.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    const view = { id: 'view', developerName: 'Saved', label: 'Saved', visibility: 'Private', filterScope: 'Everything', builtin: null, ownedByMe: true, columns: ['Name'], filters: [{field:'Name',operation:'equals',value:'Example'}], sortField: 'Name', sortDirection: 'ASC' };
    const fields = [{name:'Name',label:'Name',type:'string',sortable:true,filterable:true}];
    const html = await renderToString(createSSRApp({render:()=>h('div',[h(Picker,{views:[view],selected:'view',disabled:false}),h(Editor,{object:'Account',view,fields})])}));
    for (const name of ['List view', 'Owner scope', 'Visibility', 'Field', 'Operator', 'Add column', 'Sort by', 'Sort direction'])
      assert.ok(html.includes(`aria-label="${name}"`), name);
  } finally { await server.close(); }
});
