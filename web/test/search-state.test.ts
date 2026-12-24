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

for (const text of ['John S', 'a b', '𐐀', 'John (S)', 'ab\u0085c', 'AND a']) {
  test(`each term needs two code points: ${JSON.stringify(text)}`, async t => {
    t.mock.timers.enable({ apis: ['setTimeout'] });
    const calls: string[] = [];
    const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return { searchRecords: [] }; } });
    s.input(text); t.mock.timers.tick(250); await flush();
    assert.equal(s.message, 'search.tooShort'); assert.deepEqual(calls, []);
    await s.search(text); assert.equal(s.message, 'search.tooShort'); assert.deepEqual(calls, []);
  });
}
test('multiword and multi-code-point terms stay valid, including literal operator words', async () => {
  const calls: string[] = [];
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return { searchRecords: [] }; } });
  for (const text of ['ab cd', '𐐀𐐁', 'ab AND cd', '(ab cd)', 'ab* cd*']) {
    await s.search(text); assert.equal(s.message, '');
    assert.equal(new URLSearchParams(calls.at(-1)!.split('?')[1]).get('q'), text);
  }
  assert.equal(calls.length, 5);
});
test('400 INVALID_SEARCH uses the too-short hint; other failures retain the generic message', async () => {
  const { ApiError } = await import('../src/api.ts');
  for (const [status, code, expected] of [[400, 'INVALID_SEARCH', 'search.tooShort'], [500, 'INVALID_SEARCH', 'search.failed'], [400, 'INVALID_TYPE', 'search.failed']] as const) {
    const s = new SearchState({ objects: async () => objects, request: async () => { throw new ApiError(status, code); } });
    await s.search('valid'); assert.equal(s.message, expected);
  }
});
test('recent rows wait for object labels and discard stale metadata as well as rows', async () => {
  let finish!: (o: SearchObject[]) => void;
  const s = new SearchState({ objects: () => new Promise(resolve => { finish = resolve; }), request: async () => [record('Recent')] });
  const pending = s.focus(); await flush(); assert.deepEqual(s.rows, []);
  finish([{ ...objects[0]!, label: 'Konten' }]); await pending;
  assert.equal(s.objects[0]?.label, 'Konten'); assert.equal(s.rows[0]?.Name, 'Recent');
  const stale = s.focus(); s.close(); finish([{ ...objects[0]!, label: 'Old' }]); await stale;
  assert.equal(s.objects[0]?.label, 'Konten'); assert.deepEqual(s.rows, []);
});
test('groups omit objects without matches', async () => {
  const s = new SearchState({ objects: async () => objects, request: async () => ({ searchRecords: [record('Acme')] }) });
  await s.search('acme');
  assert.deepEqual(s.groups.map(g => g.object.name), ['Account']);
  assert.equal(s.groups[0]?.rows[0]?.Name, 'Acme');
});

test('secondary fields skip reference and id types, with no secondary when only references remain', async () => {
  const { bootstrap, signOut } = await import('../src/session.ts');
  const { searchObjects } = await import('../src/search/search-state.ts');
  const originalFetch = globalThis.fetch, originalLocation = globalThis.location;
  Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
  const fields = [
    { name: 'Name', nameField: true, type: 'string' },
    { name: 'OwnerId', type: 'reference', relationshipName: 'Owner' },
    { name: 'OtherId', type: 'id' }, { name: 'Phone', type: 'phone' },
  ];
  try {
    for (const withPhone of [true, false]) {
      globalThis.fetch = async path => {
        const p = String(path);
        if (p === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
        if (p.endsWith('/sobjects')) return Response.json({ sobjects: [{ name: 'Account', labelPlural: 'Accounts', searchable: true, queryable: true }] });
        if (p.endsWith('/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ layoutRows: [{ layoutItems: [{ layoutComponents: fields.map(f => ({ type: 'Field', value: f.name })) }] }] }] }] });
        return Response.json({ name: 'Account', fields: withPhone ? fields : fields.slice(0, 3) });
      };
      await bootstrap(); const [o] = await searchObjects();
      assert.equal(o?.secondary, withPhone ? 'Phone' : undefined);
      assert.deepEqual(o?.fields, withPhone ? ['Id', 'Name', 'Phone'] : ['Id', 'Name']);
      globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut();
    }
  } finally {
    globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = originalFetch;
    Object.defineProperty(globalThis, 'location', { configurable: true, value: originalLocation });
  }
});
test('refresh keeps the current results and limits until the new results arrive', async () => {
  const calls: string[] = [];
  let release: (value: unknown) => void = () => {};
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return calls.length < 3 ? { searchRecords: [record('Old')] } : new Promise(r => { release = r; }); } });
  await s.search('acme'); await s.more('Account');
  const pending = s.refresh(); await flush();
  assert.equal(s.rows[0]?.Name, 'Old'); assert.equal(s.groups.length, 1);
  assert.equal(new URLSearchParams(calls[2]!.split('?')[1]).get('Account.limit'), '50');
  release({ searchRecords: [record('New')] }); await pending;
  assert.equal(s.rows[0]?.Name, 'New');
});

test('a failed refresh or Show more drops the old results, so only the message shows', async () => {
  let fail = false;
  const s = new SearchState({ objects: async () => objects, request: async () => { if (fail) throw new Error('down'); return { searchRecords: [record('Old')] }; } });
  await s.search('acme'); assert.equal(s.rows.length, 1);
  fail = true; await s.refresh();
  assert.equal(s.message, 'search.failed'); assert.deepEqual(s.rows, []); assert.equal(s.groups.length, 0);
  fail = false; await s.search('acme'); fail = true; await s.more('Account');
  assert.equal(s.message, 'search.failed'); assert.deepEqual(s.rows, []);
});

test('a chosen type limits the suggestions, the results and the recent records', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls: string[] = [];
  const contact = { ...record('Recent contact'), attributes: { type: 'Contact', url: '' } };
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return p.startsWith('recent') ? [record('Recent account'), contact] : { searchRecords: [] }; } });
  const scope = () => new URLSearchParams(calls.at(-1)!.split('?')[1]).getAll('sobject');
  s.setType('Contact'); assert.equal(calls.length, 0, 'choosing a type in a closed box asks for nothing'); assert.equal(s.expanded, false);
  await s.focus(); assert.deepEqual(s.rows.map(r => r.Name), ['Recent contact']);
  s.input('acme'); t.mock.timers.tick(250); await flush(); assert.deepEqual(scope(), ['Contact']);
  s.setType('Account'); t.mock.timers.tick(250); await flush(); assert.deepEqual(scope(), ['Account'], 'an open box searches again');
  await s.search('acme'); assert.deepEqual(scope(), ['Account']);
  s.setType(''); await s.search('acme'); assert.deepEqual(scope(), ['Account', 'Contact']);
});
test('a type the user cannot search counts as All', async () => {
  const calls: string[] = [];
  const s = new SearchState({ objects: async () => objects, request: async p => { calls.push(p); return { searchRecords: [] }; } });
  s.setType('Hidden__c'); await s.search('acme');
  assert.deepEqual(new URLSearchParams(calls[0]!.split('?')[1]).getAll('sobject'), ['Account', 'Contact']);
});
