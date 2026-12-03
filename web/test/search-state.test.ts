import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SearchState, type SearchObject } from '../src/search/search-state.ts';
const objects: SearchObject[] = [{ name: 'Account', label: 'Accounts', fields: ['Id', 'Name', 'Industry'], secondary: 'Industry' }, { name: 'Contact', label: 'Contacts', fields: ['Id', 'Name'] }];
const record = (Name: string) => ({ Id: '001000000000001AAA', Name, attributes: { type: 'Account', url: '' } });
const flush = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };
test('short and wildcard-only input sends nothing and exposes a localized hint', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls: string[] = [];
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return []; } });
  for (const q of ['a', '***', '{']) { s.input(q); t.mock.timers.tick(250); await flush(); assert.equal(s.message, 'search.tooShort'); }
  assert.deepEqual(calls, []);
});
test('acme is debounced exactly 250 ms, requests raw terms and each object with five results', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls: string[] = [];
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return { searchRecords: [record('Acme')] }; } });
  s.input('acme'); t.mock.timers.tick(249); await flush(); assert.equal(calls.length, 0);
  t.mock.timers.tick(1); await flush(); assert.equal(calls.length, 1);
  const p = new URLSearchParams(calls[0]!.split('?')[1]);
  assert.equal(p.get('q'), 'acme'); assert.deepEqual(p.getAll('sobject'), ['Account', 'Contact']);
  assert.equal(p.get('Account.fields'), 'Id,Name,Industry'); assert.equal(p.get('Account.limit'), '5');
  assert.equal(s.rows[0]?.Name, 'Acme');
  s.input('{acme}&x'); t.mock.timers.tick(250); await flush();
  assert.equal(new URLSearchParams(calls[1]!.split('?')[1]).get('q'), '{acme}&x');
});
test('a response for ac cannot replace acme even during the new debounce', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let finish!: (r: unknown) => void;
  const s = new SearchState({ objects: async () => objects, request: async p => p.includes('q=ac&') ? new Promise(resolve => { finish = resolve; }) : { searchRecords: [record('new')] } });
  s.input('ac'); t.mock.timers.tick(250); await flush();
  s.input('acme'); finish({ searchRecords: [record('old')] }); await flush(); assert.equal(s.rows.length, 0);
  t.mock.timers.tick(250); await flush(); assert.equal(s.rows[0]?.Name, 'new');
});
test('empty focus loads recent once and closing discards an outstanding response', async () => {
  const calls: string[] = [];
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return [record('Recent')]; } });
  await s.focus(); assert.deepEqual(calls, ['recent?limit=10']); assert.equal(s.rows[0]?.Name, 'Recent');
  s.close(); assert.equal(s.expanded, false);
});
test('results use 25 per object and load more raises only the chosen object by 25', async () => {
  const calls: string[] = [];
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return { searchRecords: [record('Result')] }; } });
  await s.search('acme'); await s.more('Account');
  const p = new URLSearchParams(calls[1]!.split('?')[1]);
  assert.equal(p.get('Account.limit'), '50'); assert.equal(p.get('Contact.limit'), '25');
});
test('empty allowed scope never sends an unscoped search and failures use a safe localized message', async () => {
  let calls = 0;
  const s = new SearchState({ objects: async () => [], request: async () => { calls++; return {}; } });
  await s.search('acme'); assert.equal(calls, 0);
  const failed = new SearchState({ objects: async () => objects, request: async () => { throw new Error('private'); } });
  await failed.search('acme'); assert.equal(failed.message, 'search.failed');
});

test('recent completion cannot reopen or repopulate a closed box', async () => {
  let finish!: (r: unknown) => void;
  const s = new SearchState({ objects: async () => objects, request: () => new Promise(resolve => { finish = resolve; }) });
  const pending = s.focus(); s.close(); finish([record('old')]); await pending;
  assert.deepEqual(s.rows, []); assert.equal(s.expanded, false); assert.equal(s.loading, false);
});

test('describe-global filters unavailable objects and list columns exclude hidden fields', async () => {
  const { bootstrap, signOut } = await import('../src/session.ts');
  const { searchObjects } = await import('../src/search/search-state.ts');
  const originalFetch = globalThis.fetch, originalLocation = globalThis.location;
  Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
  const calls: string[] = [];
  globalThis.fetch = async path => {
    const p = String(path); calls.push(p);
    if (p === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
    if (p.endsWith('/sobjects')) return Response.json({ sobjects: [
      { name: 'Account', labelPlural: 'Accounts', searchable: true, queryable: true },
      { name: 'Denied', searchable: true, queryable: false }, { name: 'User', searchable: false, queryable: true },
    ] });
    if (p.endsWith('/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ layoutRows: [{ layoutItems: [{ layoutComponents: ['Name', 'Secret', 'Industry'].map(value => ({ type: 'Field', value })) }] }] }] }] });
    return Response.json({ name: 'Account', fields: [{ name: 'Name', nameField: true, type: 'string' }, { name: 'Industry', type: 'string' }] });
  };
  try {
    await bootstrap(); assert.deepEqual(await searchObjects(), [objects[0]]);
    assert.ok(!calls.some(p => /Denied|User/.test(p)));
  } finally {
    globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = originalFetch;
    Object.defineProperty(globalThis, 'location', { configurable: true, value: originalLocation });
  }
});
