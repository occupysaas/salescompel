import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { readFile } from 'node:fs/promises';
test('record view renders readable layout fields, formatted compound values, actions in a full-page modal, and a not-found modal', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t9-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, hmr: { port: 24789 } }, appType: 'custom' });
  try {
    const { default: View } = await server.ssrLoadModule('/src/records/RecordView.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    const state = { object: 'Thing__c', id: 'a'.repeat(15), record: { Name: { firstName: 'Ada', lastName: 'Example' }, Address: { street: '1 Main', city: 'Test' }, OwnerId: '005000000000001AAA', Owner: { Id: '005000000000001AAA', Name: 'Owner', attributes: { type: 'User' } }, Amount: '123.50', Secret: 'private' }, description: { name: 'Thing__c', updateable: true, deletable: true, fields: [{ name: 'Name', label: 'Name', type: 'string', nameField: true }, { name: 'Address', type: 'address' }, { name: 'OwnerId', type: 'reference', relationshipName: 'Owner', referenceTo: ['User'] }, { name: 'Amount', type: 'currency', scale: 2 }] }, sections: [{ heading: 'Details', useHeading: true, columns: 2, rows: [[{ fields: ['Name', 'Secret', 'Address', 'OwnerId', 'Amount'] }]] }], related: [], stored: [{ name: 'Formula__c', label: 'Formula', type: 'formula' }], currency: 'EUR', deleting: false, notFound: false };
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    async function render() { const app = createSSRApp({ render: () => h(View, { state }) }); app.use(router).use(i18n); return renderToString(app); }
    let html = await render();
    // A full-page modal: the record name titles it and Edit sits in its title bar.
    assert.match(html, /^(?:<!--\[-->)?<dialog class="sc-modal full"/);
    const bar = /<header[^>]*>([\s\S]*?)<\/header>/.exec(html)?.[1] ?? '';
    assert.match(bar, /<h2[^>]*data-modal-title[^>]*>Ada Example(?:<!---->)?<\/h2>/);
    assert.match(bar, /href="\/r\/Thing__c\/a{15}\/edit"/);
    assert.doesNotMatch(html, /<h1/);
    assert.match(html, /<button[^>]*data-action="delete"[^>]*>Delete record<\/button>/);
    assert.match(html, /aria-expanded="true"/); assert.match(html, /Ada Example/); assert.match(html, /1 Main, Test/); assert.match(html, /€123.50/); assert.match(html, /\/r\/User\/005000000000001AAA/); assert.doesNotMatch(html, /private|Secret|\[object Object\]/);
    assert.match(html, /\/edit/); assert.match(html, /Delete record/); assert.match(html, /Stored, not enforced/); assert.match(html, /Formula/);
    const controls = /aria-controls="([^"]+)"/.exec(html)?.[1];
    assert.ok(controls); assert.ok(html.includes(`id="${controls}"`));
    state.record.Owner = null as never; state.record.OwnerId = 'id/with?#parts';
    state.description.fields[2]!.referenceTo = ['Object/with?#parts'];
    html = await render();
    assert.match(html, /href="\/r\/Object%2Fwith%3F%23parts\/id%2Fwith%3F%23parts"/);
    state.description.updateable = false; state.description.deletable = false; html = await render(); assert.doesNotMatch(html, /\/edit|Delete record/);
    // No footer: the record dialog ends after its body.
    assert.doesNotMatch(html.slice(0, html.indexOf('</dialog>')), /<footer[ >]/);
    state.notFound = true; html = await render();
    assert.match(html, /<h2[^>]*data-modal-title[^>]*>Page not found(?:<!---->)?<\/h2>/); assert.match(html, /This page is unavailable\./);
    assert.doesNotMatch(html, /Ada Example|Formula/);
  } finally { await server.close(); }
});
