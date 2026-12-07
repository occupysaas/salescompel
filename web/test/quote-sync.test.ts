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
        body: refuse && referenceId === 'lines0' ? ['ALL_OR_NONE_OPERATION_ROLLED_BACK', 'INVALID_FIELD'].map(statusCode => ({
          success: false, errors: [{ statusCode, message: 'Failure', fields: ['Quantity'] }],
        })) : refuse ? [{ errorCode: referenceId === 'line0' ? 'INVALID_FIELD' : 'PROCESSING_HALTED' }] : { id: quote },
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
    count = 25;
    assert.equal(await form.save(), null);
    assert.equal(form.error, 'INVALID_FIELD');
    assert.deepEqual(form.fieldErrors, {});
    refuse = false;
    for (const [size, batches, singles] of [[0, [], 0], [24, [], 24], [25, [25], 0], [200, [200], 0],
      [1019, [200, 200, 200, 200, 200], 19], [1020, [], 0]] as const) {
      count = size;
      const before = writes.length;
      if (size === 1020) {
        assert.equal(await form.save(), null);
        assert.equal(form.error, 'LIMIT_EXCEEDED');
        assert.equal(writes.length, before);
        continue;
      }
      assert.equal(await form.save(), quote);
      assert.equal(writes.length, before + 1);
      const request = writes.at(-1)!;
      assert.equal(request.allOrNone, true);
      const lines = request.compositeRequest.slice(1);
      const collections = lines.filter(r => r.url.endsWith('/composite/sobjects'));
      assert.deepEqual(collections.map(r => r.body.records!.length), batches);
      assert.equal(lines.filter(r => r.url === base + 'QuoteLineItem').length, singles);
      assert.deepEqual(collections.flatMap(r => r.body.records!), Array.from({ length: size - singles }, (_, i) => ({
        attributes: { type: 'QuoteLineItem' }, ...line, Quantity: i + 2, QuoteId: '@{quote.id}',
      })));
    }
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
