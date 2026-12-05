import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { RecordState } from '../src/records/record-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
const original = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; });
test('Lead path loads API statuses once, updates Status and becomes read-only after conversion', async () => {
  let queries = 0; let status = 'a'; let converted = false; let patched: unknown;
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'token', expiresIn: 300, user: { id: 'user' } });
    if (url.includes('FROM LeadStatus')) { queries++; return Response.json({ records: [{ ApiName: 'a', MasterLabel: 'First', SortOrder: 1, IsConverted: false }, { ApiName: 'b', MasterLabel: 'Second', SortOrder: 2, IsConverted: false }, { ApiName: 'c', MasterLabel: 'Converted', SortOrder: 3, IsConverted: true }] }); }
    if (url.endsWith('/permissions')) return Response.json({ convertLeads: true });
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [] });
    if (url.endsWith('/describe')) return Response.json({ name: 'Lead', createable: true, updateable: true, fields: [{ name: 'Status', updateable: true }] });
    if (url.includes('/sobjects/Lead/')) {
      if (init?.method === 'PATCH') { patched = JSON.parse(String(init.body)); status = 'b'; return new Response(null, { status: 204 }); }
      return Response.json({ Status: status, IsConverted: converted });
    }
    return Response.json({ records: [], storedFields: [] });
  };
  await bootstrap(); const state = new RecordState(); await state.open('Lead', '00Q000000000001AAA');
  assert.equal(queries, 1); assert.equal(state.canConvert, true);
  state.description!.updateable = false; assert.equal(state.canConvert, false); state.description!.updateable = true;
  assert.equal(await state.saveStage('b'), true); assert.deepEqual(patched, { Status: 'b' }); assert.equal(state.stageFocusTarget, 'b');
  assert.equal(await state.saveStage('c'), false);
  converted = true; await state.refresh(); assert.equal(state.canConvert, false); assert.equal(state.canEditStage, false);
  assert.equal(await state.saveStage('a'), false);
});
