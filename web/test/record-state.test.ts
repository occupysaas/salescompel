import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { actionAnnouncement } from '../src/app/announcements.ts';
import { RecordState } from '../src/records/record-state.ts';
import { RelatedState } from '../src/records/related-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
const originalFetch = globalThis.fetch;
const id = '001000000000001AAA';
const related = { name: 'Children', label: 'Children', sobject: 'Child__c', field: 'Parent__c', columns: [{ name: 'Name', label: 'Name' }], sort: [{ column: 'Name', ascending: true }], limitRows: 5 };
const fields = [{ name: 'Name', nameField: true, type: 'string' }, { name: 'Parent__c', type: 'reference', relationshipName: 'Parent__r', referenceTo: ['Thing__c'] }];
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = originalFetch; });
async function setup(handler?: (url: string, method?: string) => Response | undefined | Promise<Response | undefined>, hidden = false) {
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u', locale: 'en_US' } });
    const response = await handler?.(url, init?.method); if (response) return response;
    if (url.endsWith('/sobjects')) return Response.json({ sobjects: hidden ? [] : [{ name: 'Child__c', queryable: true }] });
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ heading: 'Main', columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }, { type: 'Field', value: 'Secret__c' }] }] }] }], relatedLists: [related] }] });
    if (url.endsWith('/describe')) return Response.json({ name: url.includes('/Child__c/') ? 'Child__c' : 'Thing__c', fields, updateable: true, deletable: true, createable: true });
    if (url.endsWith('/storedFields')) return Response.json({ storedFields: [{ name: 'Formula__c', label: 'Formula', type: 'formula' }] });
    if (url.includes('FROM Organization')) return Response.json({ records: [{ DefaultCurrencyIsoCode: 'EUR' }] });
    if (url.includes('/query')) return Response.json({ records: [] });
    return Response.json({ Id: id, Name: 'Example' });
  };
  await bootstrap();
}
test('record loads layout, readable related lists, currency and stored definitions; deletes through public REST', async () => {
  let deleted = '';
  await setup((url, method) => { if (method === 'DELETE') { deleted = url; return new Response(null, { status: 204 }); } return undefined; });
  const state = new RecordState(); await state.open('Thing__c', id);
  assert.equal(state.record.Name, 'Example'); assert.equal(state.related.length, 1); assert.equal(state.currency, 'EUR'); assert.equal(state.stored[0]?.name, 'Formula__c'); assert.equal(state.description?.updateable, true);
  assert.equal(await state.remove(), true); assert.equal(actionAnnouncement.value, 'a11y.deleted'); assert.equal(deleted, `/services/data/v65.0/sobjects/Thing__c/${id}`);
});
test('record 404 becomes shared not-found state; other errors reveal code only', async () => {
  await setup(url => url.endsWith(id) ? Response.json([{ errorCode: 'NOT_FOUND', message: 'private' }], { status: 404 }) : undefined);
  const state = new RecordState(); await state.open('Thing__c', id); assert.equal(state.notFound, true); assert.equal(state.error, '');
  await setup(url => url.endsWith(id) ? Response.json([{ errorCode: 'DENIED', message: 'private' }], { status: 403 }) : undefined);
  await state.open('Thing__c', id); assert.equal(state.notFound, false); assert.equal(state.error, 'DENIED');
});
test('unreadable child objects and columns suppress related lists', async () => {
  await setup(undefined, true); const state = new RecordState(); await state.open('Thing__c', id); assert.equal(state.related.length, 0);
  await signOut(); await setup(url => url.includes('/Child__c/describe') ? Response.json({ name: 'Child__c', fields: [] }) : undefined);
  await state.open('Thing__c', id); assert.equal(state.related.length, 0);
});
test('related full page buffers 50 rows and follows safe locators; preview is limited to five', async () => {
  const queries: string[] = [];
  await setup(url => {
    if (!url.includes('/query')) return undefined;
    queries.push(url);
    return Response.json(url.endsWith('/next') ? { records: [{ Id: 'last' }] } : { records: Array.from({ length: 75 }, (_, i) => ({ Id: String(i), Name: `Child ${i}` })), nextRecordsUrl: '/services/data/v65.0/query/next' });
  });
  const state = new RelatedState(); await state.open('Thing__c', id, 'Children');
  assert.equal(state.rows.length, 50); assert.equal(state.hasMore, true); assert.doesNotMatch(queries[0]!, / LIMIT /);
  await state.more(); assert.equal(state.rows.length, 76); assert.equal(state.hasMore, false);
  const preview = new RelatedState(); await preview.open('Thing__c', id, 'Children', 5); assert.equal(preview.rows.length, 5); assert.match(queries.at(-1)!, /LIMIT 5/); assert.equal(preview.hasMore, false);
});
test('related unknown relationship is not found and malicious locator never receives token', async () => {
  await setup(url => url.includes('/query') ? Response.json({ records: [], nextRecordsUrl: 'https://evil.invalid/query/next' }) : undefined);
  const state = new RelatedState(); await state.open('Thing__c', id, 'Missing'); assert.equal(state.notFound, true);
  await state.open('Thing__c', id, 'Children'); await state.more(); assert.equal(state.error, 'INVALID_LOCATOR');
});
test('related preview retry stays limited', async () => {
  let fail = true; const queries: string[] = [];
  await setup(url => {
    if (!url.includes('/query')) return undefined;
    if (url.includes('FROM Organization')) return undefined;
    queries.push(url);
    if (fail) return Response.json([{ errorCode: 'DENIED', message: 'private text' }], { status: 403 });
    return Response.json({ records: [{ Id: 'child' }] });
  });
  const state = new RelatedState(); await state.open('Thing__c', id, 'Children', 5);
  assert.equal(state.error, 'DENIED'); fail = false; await state.retry();
  assert.equal(state.rows.length, 1); assert.match(queries.at(-1)!, /LIMIT 5/); assert.equal(state.error, '');
});
test('stale record and related completions cannot overwrite a newer route', async () => {
  let finish: ((r: Response) => void) | undefined; let calls = 0;
  await setup(url => url.endsWith(id) && ++calls === 1 ? new Promise(resolve => { finish = resolve; }) : undefined);
  const state = new RecordState(); const old = state.open('Thing__c', id);
  while (!finish) await new Promise(resolve => setImmediate(resolve));
  await state.open('Other__c', 'a'.repeat(15)); finish(Response.json({ Name: 'Old' })); await old;
  assert.equal(state.object, 'Other__c'); assert.equal(state.record.Name, 'Example'); assert.equal(state.loading, false);
  await signOut(); calls = 0;
  await setup(url => url.includes('FROM Child__c') && ++calls === 1 ? new Promise(resolve => { finish = resolve; }) : undefined);
  const relatedState = new RelatedState(); finish = undefined;
  const previous = relatedState.open('Thing__c', id, 'Children');
  while (!finish) await new Promise(resolve => setImmediate(resolve));
  await relatedState.open('Thing__c', id, 'Missing'); finish(Response.json({ records: [{ Id: 'old' }] })); await previous;
  assert.equal(relatedState.notFound, true); assert.equal(relatedState.rows.length, 0);
});
test('related page rejects hidden parents and retries failed locators without losing existing rows', async () => {
  await setup(url => url.endsWith(id) ? Response.json([{ errorCode: 'NOT_FOUND' }], { status: 404 }) : undefined);
  const state = new RelatedState(); await state.open('Thing__c', id, 'Children'); assert.equal(state.notFound, true);
  await signOut(); let fail = true;
  await setup(url => {
    if (url.includes('FROM Child__c')) return Response.json({ records: Array.from({ length: 50 }, (_, i) => ({ Id: String(i) })), nextRecordsUrl: '/services/data/v65.0/query/next' });
    if (url.endsWith('/query/next')) return fail ? Response.json([{ errorCode: 'DENIED', message: 'private' }], { status: 403 }) : Response.json({ records: [{ Id: 'last' }] });
    return undefined;
  });
  await state.open('Thing__c', id, 'Children'); await state.more(); assert.equal(state.error, 'DENIED'); assert.equal(state.rows.length, 50); assert.equal(state.hasMore, true);
  fail = false; await state.retry(); assert.equal(state.rows.length, 51); assert.equal(state.error, '');
});
for (const failed of ['currency', 'stored', 'both']) test(`optional ${failed} failure preserves the record and independent defaults`, async () => {
  await setup(url => {
    if ((failed !== 'stored' && url.includes('FROM Organization')) || (failed !== 'currency' && url.endsWith('/storedFields'))) {
      return Response.json([{ errorCode: 'INSUFFICIENT_ACCESS' }], { status: 403 });
    }
    return undefined;
  });
  const state = new RecordState(); await state.open('Thing__c', id);
  assert.equal(state.record.Name, 'Example'); assert.equal(state.error, ''); assert.equal(state.notFound, false);
  assert.equal(state.currency, failed === 'stored' ? 'EUR' : 'USD');
  assert.equal(state.stored.length, failed === 'currency' ? 1 : 0);
  assert.equal(state.description?.name, 'Thing__c'); assert.equal(state.loading, false);
});
test('record renders before optional loads finish and stale extras cannot overwrite a newer record', async () => {
  let finish!: (response: Response) => void; let calls = 0;
  await setup(url => url.includes('FROM Organization') && ++calls === 1 ? new Promise(resolve => { finish = resolve; }) : undefined);
  const state = new RecordState(); const old = state.open('Thing__c', id);
  while (!finish) await new Promise(resolve => setImmediate(resolve));
  assert.equal(state.record.Name, 'Example'); assert.equal(state.loading, false);
  await state.open('Other__c', 'a'.repeat(15)); finish(Response.json({ records: [{ DefaultCurrencyIsoCode: 'GBP' }] })); await old;
  assert.equal(state.currency, 'EUR'); assert.equal(state.object, 'Other__c');
});
test('embedded related list uses resolved context with exactly one child-query request, layout limit and reusable retry', async () => {
  const requests: string[] = []; let fail = false;
  await setup(url => {
    requests.push(url);
    if (url.includes('FROM Child__c')) return fail ? Response.json([{ errorCode: 'DENIED' }], { status: 403 }) : Response.json({ records: Array.from({ length: 7 }, (_, i) => ({ Id: String(i), Name: `Child ${i}` })) });
    return undefined;
  });
  const parent = new RecordState(); await parent.open('Thing__c', id);
  const resolved = { ...parent.related[0]!, limitRows: 2 };
  requests.length = 0;
  const state = new RelatedState(); await state.openEmbedded(resolved, id, parent.currency);
  assert.equal(requests.length, 1); assert.match(requests[0]!, /SELECT Id,Name FROM Child__c WHERE Parent__c = .*LIMIT 2$/);
  assert.equal(state.rows.length, 2); assert.equal(state.currency, 'EUR'); assert.equal(state.description?.createable, true);
  assert.equal(state.hasMore, false); assert.equal(state.columns[0]?.nameField, true);
  requests.length = 0; fail = true; await state.openEmbedded(resolved, id, 'EUR'); assert.equal(state.error, 'DENIED');
  fail = false; requests.length = 0; await state.retry(); assert.equal(requests.length, 1); assert.equal(state.rows.length, 2);
  requests.length = 0; await state.openEmbedded({ ...resolved, limitRows: 0 }, id, 'USD');
  assert.equal(requests.length, 1); assert.match(requests[0]!, /LIMIT 5$/); assert.equal(state.rows.length, 5);
});

test('read-only record delete is localized and announced while retaining the record page', async () => {
  await setup((_url, method) => method === 'DELETE' ? Response.json([{ errorCode: 'INSUFFICIENT_ACCESS_OR_READONLY', message: 'private' }], { status: 403 }) : undefined);
  const state = new RecordState(); await state.open('Thing__c', id);
  assert.equal(await state.remove(), false);
  assert.equal(state.error, 'record.deleteDenied'); assert.equal(actionAnnouncement.value, 'record.deleteDenied');
  assert.equal(state.id, id); assert.equal(state.record.Name, 'Example'); assert.equal(state.notFound, false); assert.equal(state.deleting, false);
});

for (const locator of [
  '/services/data/v65.0/query/../../../../x',
  '/services/data/v65.0/query/../query/safe',
  '/services/data/v65.0/query/%2e%2e/query/safe',
  '/services/data/v65.0/query/%2E%2E/query/safe',
  '/services/data/v65.0/query/..\\query\\safe',
  '/services/data/v65.0/query//safe',
  '//app.example.test/services/data/v65.0/query/safe',
  'https://elsewhere.test/services/data/v65.0/query/safe',
  '/services/data/v65.0/query/safe?extra=1',
  '/services/data/v65.0/query/safe#extra',
  'query?anything',
  '/services/data/v65.0/query/safe?',
  '/services/data/v65.0/query/safe#',
  'https://@app.example.test/services/data/v65.0/query/safe',
  'https://user:password@app.example.test/services/data/v65.0/query/safe',
  '/services/data/v65.0/query/safe%20',
  '/services/data/v65.0/query/ safe',
  '/services/data/v65.0/./query/safe',
]) test(`rejects unsafe locator without a Bearer request: ${locator}`, async () => {
  const oldLocation = globalThis.location;
  Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
  try {
    const paths: string[] = [];
    await setup(async path => { if (!path.includes('FROM Child__c') && !path.includes('/query/')) return undefined; paths.push(path); return Response.json({ records: Array.from({ length: 50 }, (_, i) => ({ Id: String(i) })), nextRecordsUrl: locator }); });
    const state = new RelatedState(); await state.open('Thing__c', id, 'Children'); await state.more();
    assert.equal(paths.length, 1); assert.equal(state.error, 'INVALID_LOCATOR'); assert.equal(state.rows.length, 50);
  } finally { Object.defineProperty(globalThis, 'location', { configurable: true, value: oldLocation }); }
});
for (const locator of ['/services/data/v64.0/query/abc-123', 'https://app.example.test/services/data/v64.0/query/abc-123']) test(`accepts same-origin locator and uses our API version: ${locator}`, async () => {
  const oldLocation = globalThis.location;
  Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
  try {
    const paths: string[] = [];
    await setup(async path => { if (!path.includes('FROM Child__c') && !path.includes('/query/')) return undefined; paths.push(path); return Response.json(path.includes('?') ? { records: Array.from({ length: 50 }, (_, i) => ({ Id: String(i) })), nextRecordsUrl: locator } : { records: [{ Id: 'last' }] }); });
    const state = new RelatedState(); await state.open('Thing__c', id, 'Children'); await state.more();
    assert.deepEqual(paths.slice(1), ['/services/data/v65.0/query/abc-123']); assert.equal(state.rows.length, 51); assert.equal(state.error, '');
  } finally { Object.defineProperty(globalThis, 'location', { configurable: true, value: oldLocation }); }
});

test('FOR VIEW is once per page open, fire-and-forget, silently fails and rejects malformed IDs', async () => {
  const queries: string[] = [];
  await setup(url => {
    if (url.endsWith('FOR VIEW')) { queries.push(url); return Response.json([{ errorCode: 'DENIED' }], { status: 403 }); }
    return undefined;
  });
  const s = new RecordState(); await s.open('Thing__c', id); await s.refresh();
  assert.equal(queries.length, 1); assert.ok(queries[0]!.endsWith(`SELECT Id FROM Thing__c WHERE Id = '${id}' FOR VIEW`)); assert.equal(s.error, '');
  for (const invalid of ["bad'id", 'a'.repeat(16), 'a'.repeat(17)]) {
    await s.open('Thing__c', invalid); assert.equal(queries.length, 1);
  }
});

test('readableRelated keeps readable campaign columns in the display and query', async () => {
  const { readableRelated } = await import('../src/records/record-data.ts');
  const columns = ['Status', 'Campaign.StartDate', 'Campaign.EndDate', 'Contact.Email']
    .map(name => ({ name, label: name }));
  await setup(url => {
    if (url.endsWith('/sobjects')) return Response.json({ sobjects:
      ['Campaign', 'CampaignMember', 'Contact'].map(name => ({ name, queryable: true })) });
    if (url.endsWith('/CampaignMember/describe')) return Response.json({ fields: [
      { name: 'LeadId' }, { name: 'Status', type: 'picklist' },
      { name: 'CampaignId', relationshipName: 'Campaign', referenceTo: ['Campaign'] },
    ] });
    if (url.endsWith('/Campaign/describe')) return Response.json({ fields: [{ name: 'StartDate', type: 'date' }] });
  });
  const [list] = await readableRelated([{ name: 'History', label: 'History', sobject: 'CampaignMember', field: 'LeadId', columns }]);
  assert.deepEqual(list?.columns, columns.slice(0, 2));
  assert.deepEqual(list?.columnFields?.map(f => [f.name, f.type]), [['Status', 'picklist'], ['Campaign.StartDate', 'date']]);
});
test('related refresh reloads the first page in place, keeping the rows on screen until the new ones arrive', async () => {
  let rows = [{ Id: 'first' }]; let release: ((r: Response) => void) | undefined; let hold = false;
  await setup(url => {
    if (!url.includes('FROM Child__c')) return undefined;
    if (hold) return new Promise(resolve => { release = resolve; });
    return Response.json({ records: rows });
  });
  const state = new RelatedState(); await state.open('Thing__c', id, 'Children', 5);
  assert.deepEqual(state.rows.map(r => r.Id), ['first']);
  hold = true; rows = [{ Id: 'first' }, { Id: 'added' }];
  const pending = state.refresh();
  while (!release) await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(state.rows.map(r => r.Id), ['first']); assert.ok(state.related); assert.equal(state.loading, true);
  release(Response.json({ records: rows })); await pending;
  assert.deepEqual(state.rows.map(r => r.Id), ['first', 'added']); assert.equal(state.loading, false);
});
test('a failed related refresh drops the old rows, so only the error and Retry show', async () => {
  let fail = false;
  await setup(url => {
    if (!url.includes('FROM Child__c')) return undefined;
    return fail ? new Response(null, { status: 500 }) : Response.json({ records: [{ Id: 'first' }], nextRecordsUrl: '/services/data/v65.0/query/01gNEXT-2000' });
  });
  const state = new RelatedState(); await state.open('Thing__c', id, 'Children');
  assert.deepEqual(state.rows.map(r => r.Id), ['first']); assert.equal(state.hasMore, true);
  fail = true; await state.refresh();
  assert.ok(state.error); assert.deepEqual(state.rows, []); assert.equal(state.hasMore, false); assert.equal(state.loading, false);
});
test('a failed record refresh drops the loaded record, so no stale actions remain', async () => {
  let fail = false;
  await setup(url => fail && url.endsWith(id) ? new Response(null, { status: 500 }) : undefined);
  const state = new RecordState(); await state.open('Thing__c', id);
  assert.ok(state.description); assert.equal(state.record.Name, 'Example');
  fail = true; await state.refresh();
  assert.ok(state.error); assert.equal(state.description, null); assert.deepEqual(state.record, {});
});
test('a person account loads its person contact’s bounce fields; a business account asks for none (Plan 80, G80-29)', async () => {
  const queries: string[] = [];
  const contact = '003000000000001AAA';
  await setup(url => {
    if (url.includes('FROM Contact')) { queries.push(url); return Response.json({ records: [{ Id: contact, Email: 'ada@example.com', EmailBouncedDate: '2026-12-01T10:00:00.000Z', EmailBouncedReason: '550' }] }); }
    if (url.endsWith(`/sobjects/Account/${id}`)) return Response.json({ Id: id, Name: 'Ada', IsPersonAccount: true, PersonContactId: contact });
    return undefined;
  });
  const state = new RecordState(); await state.open('Account', id);
  assert.equal(queries.length, 1);
  assert.match(queries[0]!, new RegExp(`SELECT Id, Email, EmailBouncedDate, EmailBouncedReason FROM Contact WHERE Id = '${contact}'$`));
  assert.equal(state.personContact?.EmailBouncedDate, '2026-12-01T10:00:00.000Z');
  // A failed read leaves no bounce and does not fail the record.
  await signOut(); queries.length = 0;
  await setup(url => {
    if (url.includes('FROM Contact')) { queries.push(url); return Response.json([{ errorCode: 'INVALID_FIELD', message: 'x' }], { status: 400 }); }
    if (url.endsWith(`/sobjects/Account/${id}`)) return Response.json({ Id: id, Name: 'Ada', IsPersonAccount: true, PersonContactId: contact });
    return undefined;
  });
  await state.open('Account', id);
  assert.equal(queries.length, 1); assert.equal(state.personContact, null); assert.equal(state.error, ''); assert.equal(state.record.Name, 'Ada');
  // A business account, and a malformed person contact id, query nothing.
  for (const record of [{ Id: id, Name: 'Acme' }, { Id: id, Name: 'Odd', PersonContactId: "x' OR Id != '" }]) {
    await signOut(); queries.length = 0;
    await setup(url => {
      if (url.includes('FROM Contact')) { queries.push(url); return Response.json({ records: [] }); }
      if (url.endsWith(`/sobjects/Account/${id}`)) return Response.json(record);
      return undefined;
    });
    await state.open('Account', id);
    assert.deepEqual(queries, [], record.Name); assert.equal(state.personContact, null);
  }
});
