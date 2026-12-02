import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { describe, layouts, sobjects } from '../src/records/metadata.ts';
import { bootstrap, signOut } from '../src/session.ts';
const originalFetch = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = originalFetch; });
test('metadata uses public API with token, deduplicates and clears across sign-out', async () => {
  const paths: string[] = [];
  globalThis.fetch = async (path, init) => {
    if (path === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
    if (path === '/candidate/session/logout') return new Response(null, { status: 204 });
    assert.equal(new Headers(init?.headers).get('Authorization'), 'Bearer secret');
    paths.push(String(path));
    return Response.json(String(path).endsWith('layouts') ? { layouts: [] } : String(path).endsWith('describe') ? { name: 'Thing__c', fields: [] } : { sobjects: [{ name: 'Thing__c' }] });
  };
  await bootstrap();
  await Promise.all([describe('Thing__c'), describe('Thing__c'), layouts('Thing__c'), sobjects(), sobjects()]);
  assert.deepEqual(paths, ['/services/data/v65.0/sobjects/Thing__c/describe', '/services/data/v65.0/sobjects/Thing__c/describe/layouts', '/services/data/v65.0/sobjects']);
  await signOut(); await bootstrap(); await describe('Thing__c'); assert.equal(paths.length, 4);
});
test('failed metadata fetches can be retried', async () => {
  let calls = 0;
  globalThis.fetch = async path => {
    if (path === '/candidate/session/token') return Response.json({ accessToken: 'secret', expiresIn: 300, user: { id: 'u' } });
    return ++calls === 1 ? new Response(null, { status: 503 }) : Response.json({ layouts: [] });
  };
  await bootstrap(); await assert.rejects(layouts('Thing__c')); assert.deepEqual(await layouts('Thing__c'), { layouts: [] });
});
