import test from 'node:test';
import assert from 'node:assert/strict';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';

// Every link has accessible text (axe "link-name"): a missing name falls back to the id.
// Strip tags until none are left, so a nested "<<b>script>" cannot survive one pass.
const text = (html: string) => { let prev; do { prev = html; html = html.replace(/<[^>]*>/g, ''); } while (html !== prev); return html.replace(/[<>]/g, '').trim(); };
const links = (html: string) => [...html.matchAll(/<a\b[^>]*>(.*?)<\/a>/gs)].map(m => text(m[1]));

test('record links without a related name or title show the id', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: join(tmpdir(), 'p40-link-names-cache'), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Value } = await server.ssrLoadModule('/src/records/FieldValue.vue');
    const { default: List } = await server.ssrLoadModule('/src/records/NotesAttachmentsList.vue');
    const { NotesState } = await server.ssrLoadModule('/src/records/notes-state.ts');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const value = (object: string, record: object, field: object) =>
      renderToString(createSSRApp({ render: () => h(Value, { object, record, field, currency: 'USD' }) }).use(router).use(i18n));
    const account = { name: 'AccountId', type: 'reference', referenceTo: ['Account'], relationshipName: 'Account' };
    const cases = [
      await value('Contact', { AccountId: '001000000000001AAA' }, account),
      await value('Contact', { AccountId: '001000000000001AAA', Account: { Name: '' } }, account),
      await value('Contact', { AccountId: '001000000000001AAA', Account: { Name: null, Id: '001000000000001AAA' } }, account),
      await value('Task', { WhatId: '001000000000001AAA', What: { Type: 'Account', Name: '' } },
        { name: 'WhatId', type: 'reference', referenceTo: ['Account', 'Opportunity'], relationshipName: 'What' }),
    ];
    for (const html of cases) assert.deepEqual(links(html), ['001000000000001AAA'], html);
    assert.deepEqual(links(await value('Contact', { AccountId: '001000000000001AAA', Account: { Name: 'Acme' } }, account)), ['Acme']);

    const PARENT = '001000000000001AAA';
    const state = new NotesState(async (path: string) => {
      const q = decodeURIComponent(path);
      if (q.includes('FROM Note WHERE')) return { records: [{ Id: '002000000000001AAA', LastModifiedDate: '2026-01-01' }] };
      if (q.includes('FROM Attachment')) return { records: [{ Id: '00P000000000001AAA', Name: '', LastModifiedDate: '2026-01-02' }] };
      return { records: [] };
    });
    await state.open(PARENT);
    const html = await renderToString(createSSRApp({ render: () => h(List, { id: PARENT, state }) }).use(i18n));
    assert.deepEqual(links(html), ['00P000000000001AAA', '002000000000001AAA']);
  } finally { await server.close(); }
});
