import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { ObjectListState } from '../src/records/list-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
const originalFetch = globalThis.fetch;
const originalWindow = globalThis.window;
const originalLocation = globalThis.location;
const view = (id: string, builtin: string | null = null) => ({
  id,
  developerName: id,
  label: id,
  builtin,
  ownedByMe: true,
  visibility: 'Private',
  filterScope: 'Everything',
  filters: [],
  columns: ['Name'],
  sortField: 'Name',
  sortDirection: 'ASC',
});
afterEach(async () => {
  globalThis.fetch = async () => new Response(null, { status: 204 });
  await signOut();
  globalThis.fetch = originalFetch;
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: originalWindow,
  });
  Object.defineProperty(globalThis, 'location', {
    configurable: true,
    value: originalLocation,
  });
});
async function setup(
  query: (path: string) => Promise<Response>,
  recent = false,
  saved = '',
  columns = ['Name'],
) {
  const preferences = new Map([['salescompel.listView.Thing__c', saved]]);
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: {
      localStorage: {
        getItem: (k: string) => preferences.get(k),
        setItem: (k: string, v: string) => preferences.set(k, v),
      },
    },
  });
  Object.defineProperty(globalThis, 'location', {
    configurable: true,
    value: new URL('https://app.example.test'),
  });
  globalThis.fetch = async (path) => {
    const p = String(path);
    if (p === '/candidate/session/token')
      return Response.json({
        accessToken: 'secret',
        expiresIn: 300,
        user: { id: 'u' },
      });
    if (/listviews\/[ab]\/describe$/.test(p))
      return Response.json({
        columns: [
          { fieldNameOrPath: 'Name', hidden: false, sortable: true },
          { fieldNameOrPath: 'Id', hidden: true, sortable: true },
        ],
      });
    if (p.endsWith('/describe/layouts')) return Response.json({ layouts: [] });
    if (p.endsWith('/describe'))
      return Response.json({
        name: 'Thing__c',
        fields: [
          { name: 'Name', nameField: true, type: 'string', sortable: true },
          { name: 'Id', type: 'id', sortable: true },
        ],
      });
    if (p.endsWith('/listviews'))
      return Response.json({
        listviews: [
          { ...view('a', recent ? 'Recent' : null), columns },
          view('b'),
        ],
      });
    return query(p);
  };
  await bootstrap();
  return preferences;
}
test('opening a view requests soql then query; header sort is temporary and preference restores', async () => {
  const paths: string[] = [];
  const prefs = await setup(
    async (p) => {
      paths.push(p);
      return Response.json(
        p.includes('/soql')
          ? { query: 'SELECT Id, Name FROM Thing__c' }
          : { records: [{ Id: '1', Name: 'One' }] },
      );
    },
    false,
    'b',
  );
  const s = new ObjectListState();
  await s.open('Thing__c');
  assert.equal(s.views.selected?.id, 'b');
  assert.equal(s.rows[0]?.Id, '1');
  assert.deepEqual(paths.slice(0, 2), [
    '/services/data/v65.0/candidate/sobjects/Thing__c/listviews/b/soql',
    '/services/data/v65.0/query?q=SELECT%20Id%2C%20Name%20FROM%20Thing__c',
  ]);
  await s.sortBy('Name');
  assert.match(paths[2]!, /soql\?sort=Name&direction=DESC$/);
  assert.equal(s.views.selected?.sortDirection, 'ASC');
  await s.selectView('a');
  assert.equal(prefs.get('salescompel.listView.Thing__c'), 'a');
});
test('switching views mid-load discards stale rows', async () => {
  let finish!: (r: Response) => void;
  await setup(async (p) =>
    p.includes('/a/soql')
      ? new Promise((resolve) => {
          finish = resolve;
        })
      : Response.json(
          p.includes('/soql') ? { query: 'new' } : { records: [{ Id: 'new' }] },
        ),
  );
  const s = new ObjectListState();
  const old = s.open('Thing__c');
  while (!finish) await new Promise((resolve) => setImmediate(resolve));
  await s.selectView('b');
  finish(Response.json({ query: 'old' }));
  await old;
  assert.equal(s.rows[0]?.Id, 'new');
  assert.equal(s.views.selected?.id, 'b');
});
test('recent ordering collects query locators before slicing, with missing records dropped', async () => {
  const ids = Array.from({ length: 70 }, (_, i) => String(i));
  await setup(
    async (p) =>
      Response.json(
        p.includes('/soql')
          ? { query: 'recent', recentIds: [...ids].reverse() }
          : p.endsWith('/next')
            ? { records: ids.slice(35).map((Id) => ({ Id })) }
            : {
                records: ids.slice(0, 35).map((Id) => ({ Id })),
                nextRecordsUrl: '/services/data/v65.0/query/next',
              },
      ),
    true,
  );
  const s = new ObjectListState();
  await s.open('Thing__c');
  assert.deepEqual(
    s.rows.map((r) => r.Id),
    [...ids].reverse().slice(0, 50),
  );
  assert.equal(s.hasMore, true);
  await s.more();
  assert.deepEqual(
    s.rows.map((r) => r.Id),
    [...ids].reverse(),
  );
});
test('a stale query page cannot replace the selected view', async () => {
  let finish!: (r: Response) => void;
  await setup(async (p) =>
    p.includes('/soql')
      ? Response.json({ query: p.includes('/a/') ? 'old' : 'new' })
      : p.endsWith('q=old')
        ? new Promise((resolve) => {
            finish = resolve;
          })
        : Response.json({ records: [{ Id: 'new' }] }),
  );
  const s = new ObjectListState();
  const old = s.open('Thing__c');
  while (!finish) await new Promise((resolve) => setImmediate(resolve));
  await s.selectView('b');
  finish(
    Response.json({
      records: [{ Id: 'old' }],
      nextRecordsUrl: '/services/data/v65.0/query/stale',
    }),
  );
  await old;
  assert.equal(s.rows[0]?.Id, 'new');
  assert.equal(s.hasMore, false);
});
test('retrying a failed recent locator still sorts the complete set before exposing rows', async () => {
  let fail = true;
  const ids = Array.from({ length: 70 }, (_, i) => String(i));
  await setup(
    async (p) =>
      p.includes('/soql')
        ? Response.json({ query: 'recent', recentIds: [...ids].reverse() })
        : p.endsWith('/next')
          ? fail
            ? Response.json([{ errorCode: 'REQUEST_FAILED' }], { status: 500 })
            : Response.json({ records: ids.slice(60).map((Id) => ({ Id })) })
          : Response.json({
              records: ids.slice(0, 60).map((Id) => ({ Id })),
              nextRecordsUrl: '/services/data/v65.0/query/next',
            }),
    true,
  );
  const s = new ObjectListState();
  await s.open('Thing__c');
  assert.equal(s.rows.length, 0);
  assert.equal(s.error, 'REQUEST_FAILED');
  fail = false;
  await s.more();
  assert.deepEqual(
    s.rows.map((r) => r.Id),
    [...ids].reverse().slice(0, 50),
  );
});

test('explicit system columns retain saved ordering instead of disappearing as hidden metadata', async () => {
  await setup(
    async (p) =>
      Response.json(
        p.includes('/soql')
          ? { query: 'ids' }
          : { records: [{ Id: '1', Name: 'One' }] },
      ),
    false,
    '',
    ['Id', 'Name'],
  );
  const state = new ObjectListState();
  await state.open('Thing__c');
  assert.deepEqual(
    state.columns.map((f) => f.name),
    ['Id', 'Name'],
  );
});

test('recentIds disable sorting even when the view has a saved sort key', async () => {
  const requests: string[] = [];
  await setup(async (p) => {
    requests.push(p);
    return Response.json(
      p.includes('/soql')
        ? { query: 'recent', recentIds: ['1'] }
        : { records: [{ Id: '1', Name: 'One' }] },
    );
  });
  const state = new ObjectListState();
  await state.open('Thing__c');
  assert.equal(state.isRecent, true);
  const count = requests.length;
  await state.sortBy('Name');
  assert.equal(requests.length, count);
  assert.equal(state.direction, 'ASC');
});

// SOQL refuses a WHERE clause of over 4,000 characters.
const recentSetup = async (ids: string[], where: string, failOn = '') => {
  const queries: string[] = [];
  await setup(async (p) => {
    if (p.includes('/soql'))
      return Response.json({
        query: `SELECT Id, Name FROM Thing__c WHERE ${where}Id IN (${ids.map((id) => `'${id}'`).join(',')}) ORDER BY Name ASC NULLS FIRST`,
        recentIds: ids,
      });
    const q = decodeURIComponent(p.split('?q=')[1]!);
    queries.push(q);
    if (q.slice(q.indexOf(' WHERE ')).length > 4000 || (failOn && q.includes(failOn)))
      return Response.json([{ errorCode: 'QUERY_TOO_COMPLICATED' }], { status: 400 });
    const list = q.slice(q.lastIndexOf('Id IN ('));
    return Response.json({
      records: ids.filter((id) => list.includes(id)).sort().map((Id) => ({ Id })),
    });
  }, true);
  return queries;
};
const manyIds = (n: number) =>
  Array.from({ length: n }, (_, i) => `001${String(n - i).padStart(12, '0')}AAA`);

test('a Recent list of 200 ids loads in queries SOQL accepts, newest first', async () => {
  const ids = manyIds(200);
  const filter = "ParentId IN ('001000000000999AAA') AND Id IN ('001000000000998AAA') AND ";
  const queries = await recentSetup(ids, filter);
  const s = new ObjectListState();
  await s.open('Thing__c');
  assert.equal(s.error, '');
  assert.equal(queries.length, 2);
  for (const q of queries) {
    assert.ok(q.includes(filter));
    assert.ok(q.endsWith(') ORDER BY Name ASC NULLS FIRST'));
  }
  while (s.hasMore) await s.more();
  assert.deepEqual(s.rows.map((r) => r.Id), ids);
});

test('a Recent list of 100 ids stays one query', async () => {
  const queries = await recentSetup(manyIds(100), '');
  await new ObjectListState().open('Thing__c');
  assert.equal(queries.length, 1);
});

test('a Recent list shows no rows when one of its queries fails', async () => {
  const ids = manyIds(200);
  await recentSetup(ids, '', ids[199]);
  const s = new ObjectListState();
  await s.open('Thing__c');
  assert.equal(s.error, 'QUERY_TOO_COMPLICATED');
  assert.equal(s.rows.length, 0);
  assert.equal(s.hasMore, false);
});
