import test from 'node:test';
import assert from 'node:assert/strict';
import { bootstrap, signOut } from '../src/session.ts';
import { changeSync } from '../src/records/quote-sync.ts';
import { FormState } from '../src/records/form-state.ts';

const opportunity = '006000000000001AAA', quote = '0Q0000000000001AAA';
const line = { PricebookEntryId: '01u000000000001AAA', Quantity: 2, UnitPrice: 11, Discount: 5,
  Description: 'Desk', ServiceDate: '2026-12-16', SortOrder: 1 };
test('New Quote prefills the opportunity and saves the quote and its products atomically', async t => {
  const fields = [{ name: 'OpportunityId', type: 'reference', referenceTo: ['Opportunity'], createable: true }];
  let refuse = false, count = 2;
  const writes: { allOrNone: boolean; compositeRequest: { referenceId: string; url: string; body: { records?: unknown[] } }[] }[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url.endsWith('/describe')) return Response.json({ name: 'Quote', fields });
    if (url.endsWith('/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'OpportunityId' }] }] }] }] }] });
    if (decodeURIComponent(url).includes('FROM OpportunityLineItem')) {
      const query = decodeURIComponent(url).split('?q=')[1]!;
      assert.deepEqual(query.split(' FROM ')[0]!.slice('SELECT '.length).split(','), Object.keys(line));
      assert.ok(query.includes(`WHERE OpportunityId = '${opportunity}'`));
      return Response.json({ records: Array.from({ length: count }, (_, i) => ({ ...line, Id: 'ignored', Quantity: 2 + i })) });
    }
    if (url.includes('/query?')) return Response.json({ records: [] });
    if (url.endsWith('/composite')) {
      assert.equal(init.method, 'POST');
      writes.push(JSON.parse(String(init.body)));
      const compositeResponse = writes.at(-1)!.compositeRequest.map(({ referenceId }) => ({
        referenceId, httpStatusCode: refuse ? 400 : 201,
        body: refuse ? [{ errorCode: referenceId === 'line0' ? 'INVALID_FIELD' : 'PROCESSING_HALTED' }] : { id: quote },
      }));
      return Response.json({ compositeResponse });
    }
    return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
  });
  await bootstrap();
  try {
    const form = new FormState();
    await form.open('Quote', '', `OpportunityId:${opportunity}`);
    assert.equal(form.values.OpportunityId, opportunity);
    assert.equal(await form.save(), quote);
    const base = '/services/data/v65.0/sobjects/';
    assert.deepEqual(writes, [{ allOrNone: true, compositeRequest: [
      { method: 'POST', referenceId: 'quote', url: base + 'Quote', body: { OpportunityId: opportunity } },
      ...[2, 3].map((Quantity, i) => ({ method: 'POST', referenceId: 'line' + i, url: base + 'QuoteLineItem',
        body: { ...line, Quantity, QuoteId: '@{quote.id}' } })),
    ] }]);
    refuse = true;
    assert.equal(await form.save(), null);
    assert.equal(form.error, 'INVALID_FIELD');
    refuse = false; count = 25;
    assert.equal(await form.save(), quote);
    const request = writes.at(-1)!;
    assert.equal(request.allOrNone, true);
    assert.ok(request.compositeRequest.length <= 25);
    const collection = request.compositeRequest[1]!;
    assert.equal(collection.url, '/services/data/v65.0/composite/sobjects');
    assert.deepEqual(collection.body.records, Array.from({ length: count }, (_, i) => ({
      attributes: { type: 'QuoteLineItem' }, ...line, Quantity: 2 + i, QuoteId: '@{quote.id}',
    })));
    count = 0;
    assert.equal(await form.save(), quote);
    assert.equal(writes.at(-1)!.compositeRequest.length, 1);
    count = 1020;
    assert.equal(await form.save(), null);
    assert.equal(form.error, 'LIMIT_EXCEEDED');
    assert.equal(writes.length, 4);
  } finally { await signOut(); }
});
test('sync confirms replacement before starting and stops by clearing the opportunity lookup', async t => {
  const bodies: unknown[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url.endsWith('/Opportunity/' + opportunity)) {
      assert.equal(init.method, 'PATCH'); bodies.push(JSON.parse(String(init.body))); return new Response(null, { status: 204 });
    }
    return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
  });
  await bootstrap();
  try {
    assert.equal(await changeSync(opportunity, quote, false, () => false), false);
    assert.deepEqual(bodies, []);
    assert.equal(await changeSync(opportunity, quote, false, () => true), true);
    assert.equal(await changeSync(opportunity, quote, true, () => assert.fail()), true);
    assert.deepEqual(bodies, [{ SyncedQuoteId: quote }, { SyncedQuoteId: null }]);
  } finally { await signOut(); }
});

test('quote actions show the current sync action and form labels identify their controls', async t => {
  const { createServer } = await import('vite');
  const { createSSRApp } = await import('vue');
  const { renderToString } = await import('vue/server-renderer');
  const server = await createServer({ server: { middlewareMode: true, ws: false, watch: null }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { default: Sync } = await server.ssrLoadModule('/src/records/QuoteSync.vue');
  for (const syncing of [true, false]) {
    const html = await renderToString(createSSRApp(Sync, { opportunity, quote, syncing, loading: false }));
    assert.ok(html.includes(syncing ? 'quote.stopSync' : 'quote.startSync'));
  }
  const { default: Field } = await server.ssrLoadModule('/src/records/FieldInput.vue');
  for (const [name, type, tag] of [['Status', 'picklist', 'select'], ['QuoteId', 'reference', 'input'], ['Quantity', 'double', 'input'],
    ['Name', 'string', 'input'], ['Description', 'textarea', 'textarea']]) {
    const html = await renderToString(createSSRApp(Field, { field: { name, type }, label: name, modelValue: '', display: '',
      disabled: false, readonly: false, creating: true, currency: 'USD', locale: 'en_US', lookupOptions: [] }));
    const id = new RegExp(`<${tag}[^>]* id="([^"]+)"`).exec(html)?.[1];
    assert.ok(id, name);
    assert.ok(html.includes(`<label for="${id}">${name}</label>`));
  }
});
