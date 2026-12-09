import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { RecycleBinState, failureKey } from '../src/records/recycle-bin-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
const original = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; });
const entry = (id: string, name = id) => ({ id, object: 'Account', name, deletedDate: '2026-12-01T10:00:00.000Z', deletedById: 'u' });
async function setup(handler: (url: string, init?: RequestInit) => Response | Promise<Response>) {
  const calls: string[] = [];
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'token', expiresIn: 300, user: { id: 'u' } });
    calls.push(`${init?.method ?? 'GET'} ${url.replace('/services/data/v65.0/', '')} ${init?.body ?? ''}`);
    return handler(url, init);
  };
  await bootstrap();
  return calls;
}
test('lists a page and loads more through next without repeating rows', async () => {
  const calls = await setup(url => url.includes('after=c1')
    ? Response.json({ records: [entry('b'), entry('c')], next: null })
    : Response.json({ records: [entry('a'), entry('b')], next: 'c1' }));
  const state = new RecycleBinState();
  await state.load();
  assert.deepEqual(state.rows.map(r => r.id), ['a', 'b']); assert.equal(state.hasMore, true);
  await state.more();
  assert.deepEqual(state.rows.map(r => r.id), ['a', 'b', 'c']); assert.equal(state.hasMore, false);
  assert.match(calls[1], /after=c1/);
});
test('restore removes the succeeded rows and keeps a failed row with its code', async () => {
  const calls = await setup((url, init) => url.endsWith('/undelete')
    ? Response.json({ results: [
      { id: 'a', success: true, errors: [] },
      { id: 'b', success: false, errors: [{ statusCode: 'DUPLICATE_VALUE', message: 'raw server text' }] },
    ] })
    : Response.json({ records: [entry('a'), entry('b'), entry('c')], next: null }));
  const state = new RecycleBinState();
  await state.load();
  state.toggle('b', true); state.toggle('a', true);
  assert.equal(await state.run('undelete'), true);
  assert.match(calls[1], /POST candidate\/recyclebin\/undelete \{"ids":\["a","b"\]\}/);
  assert.deepEqual(state.rows.map(r => r.id), ['b', 'c']);
  assert.deepEqual(state.selected, ['b']);
  assert.deepEqual(state.failures, { b: 'DUPLICATE_VALUE' });
  assert.deepEqual(state.outcome, { done: 1, failed: 1 });
});
test('failure codes map to catalog keys and unknown codes to the generic message', () => {
  assert.equal(failureKey('UNDELETE_FAILED'), 'recycleBin.error.UNDELETE_FAILED');
  assert.equal(failureKey('INSUFFICIENT_ACCESS_OR_READONLY'), 'recycleBin.error.INSUFFICIENT_ACCESS_OR_READONLY');
  assert.equal(failureKey('SOMETHING_NEW'), 'recycleBin.error.generic');
  assert.equal(failureKey(''), 'recycleBin.error.generic');
});
test('empty posts to the empty endpoint only for selected rows and nothing selected does nothing', async () => {
  const calls = await setup(url => url.endsWith('/empty')
    ? Response.json({ results: [{ id: 'a', success: true, errors: [] }] })
    : Response.json({ records: [entry('a'), entry('b')], next: null }));
  const state = new RecycleBinState();
  await state.load();
  assert.equal(await state.run('empty'), false); assert.equal(calls.length, 1);
  state.toggle('a', true);
  assert.equal(await state.run('empty'), true);
  assert.match(calls[1], /POST candidate\/recyclebin\/empty \{"ids":\["a"\]\}/);
  assert.deepEqual(state.rows.map(r => r.id), ['b']); assert.deepEqual(state.selected, []);
});
test('a list error clears the rows and a request error keeps them', async () => {
  let fail = true;
  await setup(url => url.includes('/empty') ? Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 500 })
    : fail ? Response.json([{ errorCode: 'INVALID_QUERY_LOCATOR' }], { status: 400 }) : Response.json({ records: [entry('a')], next: null }));
  const state = new RecycleBinState();
  await state.load();
  assert.equal(state.error, 'INVALID_QUERY_LOCATOR'); assert.deepEqual(state.rows, []);
  fail = false; await state.load();
  assert.equal(state.error, ''); state.toggle('a', true);
  assert.equal(await state.run('empty'), false);
  assert.equal(state.error, 'SERVER_UNAVAILABLE'); assert.equal(state.rows.length, 1);
});
test('more than 200 selected rows go in chunks of 200 and all succeed', async () => {
  const all = Array.from({ length: 201 }, (_, i) => entry(`r${i}`));
  const calls = await setup((url, init) => url.endsWith('/undelete')
    ? Response.json({ results: (JSON.parse(String(init?.body)).ids as string[]).map(id => ({ id, success: true, errors: [] })) })
    : Response.json({ records: all, next: null }));
  const state = new RecycleBinState();
  await state.load();
  all.forEach(r => state.toggle(r.id, true));
  assert.equal(await state.run('undelete'), true);
  assert.equal(calls.filter(c => c.startsWith('POST')).length, 2);
  assert.equal(state.rows.length, 0); assert.deepEqual(state.outcome, { done: 201, failed: 0 });
});
test('a request error stops the chunks and keeps the rest selected', async () => {
  const all = Array.from({ length: 201 }, (_, i) => entry(`r${i}`));
  let n = 0;
  await setup((url, init) => url.endsWith('/empty')
    ? (n++ === 0 ? Response.json({ results: (JSON.parse(String(init?.body)).ids as string[]).map(id => ({ id, success: true, errors: [] })) })
      : Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 500 }))
    : Response.json({ records: all, next: null }));
  const state = new RecycleBinState();
  await state.load();
  all.forEach(r => state.toggle(r.id, true));
  assert.equal(await state.run('empty'), false);
  assert.equal(state.rows.length, 1); assert.deepEqual(state.selected, ['r200']); assert.equal(state.error, 'SERVER_UNAVAILABLE');
});
