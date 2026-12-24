import { test, beforeEach, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { ObjectListState, cell } from '../src/records/list-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import type { Field } from '../src/api.ts';
const originalFetch = globalThis.fetch;
const originalLocation = globalThis.location;
beforeEach(() => { Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') }); });
afterEach(() => { Object.defineProperty(globalThis, 'location', { configurable: true, value: originalLocation }); });
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = originalFetch; });
async function setup(query: (path: string) => Promise<Response>) {
  globalThis.fetch = async path => {
    const url = String(path);
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/listviews')) return Response.json([{errorCode:'NOT_FOUND'}],{status:404});
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ layoutRows: [] }] }] });
    if (url.endsWith('/describe')) return Response.json({ name: 'Thing__c', labelPlural: 'Things', createable: true, fields: [{ name: 'Name', nameField: true, type: 'string' }] });
    return query(url);
  };
  await bootstrap();
}
test('list reveals 50 rows, buffers a server batch, follows nextRecordsUrl, and sorts', async () => {
  const queries: string[] = [];
  await setup(async path => { queries.push(path); return Response.json(path.endsWith('/next') ? { records: [{ Id: 'last', Name: 'Last' }] } : { records: Array.from({ length: 75 }, (_, i) => ({ Id: String(i), Name: `Name${i}` })), nextRecordsUrl: '/services/data/v65.0/query/next' }); });
  const state = new ObjectListState(); await state.open('Thing__c');
  assert.equal(state.rows.length, 50); assert.equal(state.hasMore, true); assert.equal(state.description?.createable, true);
  await state.more(); assert.equal(state.rows.length, 76); assert.equal(state.hasMore, false); assert.equal(queries[1], '/services/data/v65.0/query/next');
  await state.sortBy('Name'); assert.match(decodeURIComponent(queries[2]!), /ORDER BY Name DESC NULLS LAST, Id/); assert.equal(state.rows.length, 50);
});
test('errors expose a code only and a failed next page retries without losing rows', async () => {
  let fail = true;
  await setup(async path => path.includes('?') ? Response.json({ records: Array.from({ length: 50 }, (_, i) => ({ Id: String(i) })), nextRecordsUrl: '/services/data/v65.0/query/next' }) : fail ? Response.json([{ errorCode: 'INSUFFICIENT_ACCESS', message: 'private text' }], { status: 403 }) : Response.json({ records: [] }));
  const state = new ObjectListState(); await state.open('Thing__c'); await state.more();
  assert.equal(state.error, 'INSUFFICIENT_ACCESS'); assert.equal(state.rows.length, 50); assert.equal(state.hasMore, true);
  fail = false; await state.more(); assert.equal(state.error, ''); assert.equal(state.hasMore, false);
});
test('old query completion cannot overwrite a newer object or sort', async () => {
  let finish!: (r: Response) => void; let calls = 0;
  await setup(async () => ++calls === 1 ? new Promise(resolve => { finish = resolve; }) : Response.json({ records: [{ Id: 'new' }] }));
  const state = new ObjectListState(); const old = state.open('Thing__c');
  while (!finish) await new Promise(resolve => setImmediate(resolve));
  await state.open('Other__c'); finish(Response.json({ records: [{ Id: 'old' }] })); await old;
  assert.equal(state.rows[0]?.Id, 'new'); assert.equal(state.loading, false);
});
test('refresh keeps the selected view and temporary sort and re-queries the first page once', async () => {
  const view = (id: string) => ({ id, builtin: null, ownedByMe: true, label: id, developerName: id, visibility: 'Private', filterScope: 'Everything', filters: [], columns: ['Name'], sortField: 'Name', sortDirection: 'ASC' });
  const queries: string[] = []; const compiled: string[] = [];
  globalThis.fetch = async path => {
    const url = String(path);
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/listviews')) return Response.json({ listviews: [view('v1'), view('v2')] });
    if (url.includes('/listviews/') && url.endsWith('/describe')) return Response.json({ columns: [{ fieldNameOrPath: 'Name', hidden: false, sortable: true }] });
    if (url.includes('/soql')) { compiled.push(url); return Response.json({ query: 'SELECT Id, Name FROM Thing__c' }); }
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ layoutRows: [] }] }] });
    if (url.endsWith('/describe')) return Response.json({ name: 'Thing__c', labelPlural: 'Things', createable: true, fields: [{ name: 'Name', nameField: true, type: 'string' }] });
    queries.push(url); return Response.json({ records: [{ Id: String(queries.length), Name: 'Row' }] });
  };
  await bootstrap();
  const state = new ObjectListState(); await state.open('Thing__c');
  await state.selectView('v2'); await state.sortBy('Name');
  const views = state.views, columns = state.columns, before = queries.length;
  await state.refresh();
  assert.equal(queries.length, before + 1);
  assert.equal(state.views, views); assert.equal(state.views.selected?.id, 'v2'); assert.equal(state.columns, columns);
  assert.equal(state.sort, 'Name'); assert.equal(state.direction, 'DESC');
  assert.match(compiled.at(-1)!, /listviews\/v2\/soql\?sort=Name&direction=DESC/);
  assert.equal(state.rows[0]?.Id, String(queries.length)); assert.equal(state.loading, false);
});
test('a failed refresh clears the stale rows so a deleted record is not left actionable; retry reloads', async () => {
  let fail = false;
  await setup(async () => fail ? Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 503 }) : Response.json({ records: [{ Id: 'deleted', Name: 'Gone' }, { Id: 'kept', Name: 'Kept' }] }));
  const state = new ObjectListState(); await state.open('Thing__c');
  assert.equal(state.rows.length, 2);
  fail = true; await state.refresh();
  assert.equal(state.error, 'SERVER_UNAVAILABLE'); assert.deepEqual(state.rows, []); assert.equal(state.hasMore, false); assert.equal(state.loading, false);
  fail = false; await state.open('Thing__c');
  assert.equal(state.error, ''); assert.equal(state.rows.length, 2);
});
test('name and lookup links use canonical public record URLs; null lookups have no link', () => {
  const name = { name: 'Name', type: 'string', nameField: true } as Field;
  const owner = { name: 'OwnerId', type: 'reference', relationshipName: 'Owner', referenceTo: ['User'] } as Field;
  assert.deepEqual(cell('Thing__c', { Id: '001', Name: 'Example' }, name), { text: 'Example', to: '/r/Thing__c/001' });
  assert.deepEqual(cell('Thing__c', { Owner: { Name: 'Person', attributes: { url: '/services/data/v65.0/sobjects/User/005' } } }, owner), { text: 'Person', to: '/r/User/005' });
  assert.deepEqual(cell('Thing__c', { Owner: null }, owner), { text: '—' });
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
    await setup(async path => { paths.push(path); return Response.json({ records: Array.from({ length: 50 }, (_, i) => ({ Id: String(i) })), nextRecordsUrl: locator }); });
    const state = new ObjectListState(); await state.open('Thing__c'); await state.more();
    assert.equal(paths.length, 1); assert.equal(state.error, 'INVALID_LOCATOR'); assert.equal(state.rows.length, 50);
  } finally { Object.defineProperty(globalThis, 'location', { configurable: true, value: oldLocation }); }
});
for (const locator of ['/services/data/v64.0/query/abc-123', 'https://app.example.test/services/data/v64.0/query/abc-123']) test(`accepts same-origin locator and uses our API version: ${locator}`, async () => {
  const oldLocation = globalThis.location;
  Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
  try {
    const paths: string[] = [];
    await setup(async path => { paths.push(path); return Response.json(path.includes('?') ? { records: Array.from({ length: 50 }, (_, i) => ({ Id: String(i) })), nextRecordsUrl: locator } : { records: [{ Id: 'last' }] }); });
    const state = new ObjectListState(); await state.open('Thing__c'); await state.more();
    assert.deepEqual(paths.slice(1), ['/services/data/v65.0/query/abc-123']); assert.equal(state.rows.length, 51); assert.equal(state.error, '');
  } finally { Object.defineProperty(globalThis, 'location', { configurable: true, value: oldLocation }); }
});
test('saved-view reference IDs remain navigable when SOQL returns the raw foreign key', () => {
  const account = { name: 'AccountId', type: 'reference', relationshipName: 'Account', referenceTo: ['Account'] } as Field;
  assert.deepEqual(cell('Contact', { AccountId: '001000000000001AAA' }, account), { text: '001000000000001AAA', to: '/r/Account/001000000000001AAA' });
  assert.deepEqual(cell('Contact', {}, account), { text: '—' });
});

// A saved view asks for ids. The list shows names, so it adds each related record's name to the query.
async function related(options: { account?: 'hidden' | 'nameless'; columns?: string[] } = {}) {
  const queries: string[] = [];
  const columns = options.columns ?? ['Name', 'AccountId', 'OwnerId'];
  globalThis.fetch = async path => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/listviews')) return Response.json({ listviews: [{ id: 'v', builtin: 'All', ownedByMe: false, label: 'v', developerName: 'v', visibility: 'Everyone', filterScope: 'Everything', filters: [], columns, sortField: 'Name', sortDirection: 'ASC' }] });
    if (url.includes('/listviews/') && url.endsWith('/describe')) return Response.json({ columns: columns.map(fieldNameOrPath => ({ fieldNameOrPath, hidden: false, sortable: true })) });
    if (url.includes('/soql')) {
      const sort = new URL(url, 'https://x.test').searchParams.get('sort') ?? 'Name';
      return Response.json({ query: `SELECT ${columns.join(', ')}, Id FROM Deal__c WHERE Name != 'x ORDER BY AccountId ASC NULLS FIRST' ORDER BY ${sort} ASC NULLS FIRST, Id ASC NULLS FIRST` });
    }
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ layoutRows: [] }] }] });
    if (url.endsWith('/sobjects')) return Response.json({ sobjects: [{ name: 'Deal__c', queryable: true }, { name: 'User', queryable: true }, ...(options.account === 'hidden' ? [] : [{ name: 'Account', queryable: true }])] });
    if (url.endsWith('/Account/describe') || url.endsWith('/User/describe')) return Response.json({ name: 'X', fields: options.account === 'nameless' && url.includes('Account') ? [{ name: 'Id', type: 'id' }] : [{ name: 'Name', type: 'string', nameField: true }] });
    if (url.endsWith('/describe')) return Response.json({ name: 'Deal__c', fields: [{ name: 'Name', nameField: true, type: 'string' },
      { name: 'AccountId', type: 'reference', relationshipName: 'Account', referenceTo: ['Account'] },
      { name: 'OwnerId', type: 'reference', relationshipName: 'Owner', referenceTo: ['User'] },
      { name: 'WhatId', type: 'reference', relationshipName: 'What', referenceTo: ['Account', 'Deal__c'] }] });
    queries.push(new URL(url, 'https://x.test').searchParams.get('q')!);
    return Response.json({ records: [{ Id: '1', Name: 'Deal', AccountId: '001A', Account: { Name: 'Acme', attributes: { type: 'Account' } } }] });
  };
  await bootstrap();
  const state = new ObjectListState(); await state.open('Deal__c');
  return { state, queries };
}
test('a view shows the names of related records and sorts by them', async () => {
  const { state, queries } = await related();
  assert.equal(state.error, '');
  assert.match(queries[0]!, /^SELECT Name, AccountId, OwnerId, Id,Account\.Name,Owner\.Name FROM Deal__c /);
  assert.match(queries[0]!, / ORDER BY Name ASC NULLS FIRST, Id ASC NULLS FIRST$/);
  assert.deepEqual(cell('Deal__c', state.rows[0]!, state.columns[1]!), { text: 'Acme', to: '/r/Account/001A' });
  await state.sortBy('AccountId');
  assert.match(queries[1]!, /'x ORDER BY AccountId ASC NULLS FIRST' ORDER BY Account\.Name ASC NULLS FIRST, Id ASC NULLS FIRST$/);
});
for (const account of ['hidden', 'nameless'] as const) test(`a related object that is ${account} keeps its id and does not break the list`, async () => {
  const { state, queries } = await related({ account });
  assert.match(queries[0]!, /^SELECT Name, AccountId, OwnerId, Id,Owner\.Name FROM /);
  await state.sortBy('AccountId');
  assert.match(queries[1]!, / ORDER BY AccountId ASC NULLS FIRST, Id ASC NULLS FIRST$/);
});
test('a lookup to several objects also asks for the type, which its link needs', async () => {
  const { state, queries } = await related({ columns: ['Name', 'WhatId'] });
  assert.match(queries[0]!, /Id,What\.Name,What\.Type FROM /);
  const row = { Id: '1', WhatId: '001A', What: { Name: 'Acme', Type: 'Account', attributes: { type: 'Name' } } };
  assert.deepEqual(cell('Task', row, state.columns[1]!), { text: 'Acme', to: '/r/Account/001A' });
});
