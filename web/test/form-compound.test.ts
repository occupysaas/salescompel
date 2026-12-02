import test from 'node:test';
import assert from 'node:assert/strict';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';

test('layout compound fields expose readable component inputs and save those components', async () => {
  const before = globalThis.fetch;
  const writes: unknown[] = [];
  const fields = [
    { name: 'Name', type: 'name', nameField: true, createable: false, updateable: false },
    { name: 'FirstName', label: 'First name', type: 'string', compoundFieldName: 'Name', nillable: true, createable: true, updateable: true },
    { name: 'LastName', label: 'Last name', type: 'string', compoundFieldName: 'Name', nillable: false, createable: true, updateable: true },
  ];
  globalThis.fetch = async (path, init) => {
    const url = String(path);
    if (url.endsWith('/candidate/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'POST' && url.endsWith('/sobjects/Person__c')) {
      writes.push(JSON.parse(String(init.body)));
      return Response.json({ id: '003000000000001AAA' });
    }
    if (url.endsWith('/describe')) return Response.json({ name: 'Person__c', createable: true, fields });
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }] }] }] }] });
    if (url.includes('/query')) return Response.json({ records: [] });
    return new Response(null, { status: 204 });
  };
  try {
    await bootstrap();
    const state = new FormState();
    await state.open('Person__c');
    assert.deepEqual(state.fields.map(f => f.name), ['FirstName', 'LastName']);
    assert.deepEqual(state.sections[0].rows[0][0].fields, ['FirstName', 'LastName']);
    state.values.FirstName = 'Ada'; state.values.LastName = 'Example';
    assert.equal(await state.save(), '003000000000001AAA');
    assert.deepEqual(writes, [{ FirstName: 'Ada', LastName: 'Example' }]);
  } finally {
    await signOut(); globalThis.fetch = before;
  }
});

test('editing compound components sends only the changed updateable component', async () => {
  const before = globalThis.fetch;
  const writes: { method: string; body: unknown }[] = [];
  const id = '003000000000001AAA';
  const fields = [
    { name: 'Name', type: 'name', nameField: true, createable: false, updateable: false },
    { name: 'FirstName', type: 'string', compoundFieldName: 'Name', nillable: true, createable: true, updateable: false },
    { name: 'LastName', type: 'string', compoundFieldName: 'Name', nillable: false, createable: true, updateable: true },
  ];
  globalThis.fetch = async (path, init) => {
    const url = String(path);
    if (url.endsWith('/candidate/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'PATCH') { writes.push({ method: init.method, body: JSON.parse(String(init.body)) }); return new Response(null, { status: 204 }); }
    if (url.endsWith('/describe')) return Response.json({ name: 'Person__c', updateable: true, fields });
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }] }] }] }] });
    if (url.endsWith(`/sobjects/Person__c/${id}`)) return Response.json({ Id: id, FirstName: 'Ada', LastName: 'Example' });
    if (url.includes('/query')) return Response.json({ records: [] });
    return new Response(null, { status: 204 });
  };
  try {
    await bootstrap();
    const state = new FormState();
    await state.open('Person__c', id);
    assert.equal(state.values.FirstName, 'Ada');
    assert.equal(state.writable(state.fields.find(f => f.name === 'FirstName')!), false);
    state.values.LastName = 'Updated';
    assert.equal(await state.save(), id);
    assert.deepEqual(writes, [{ method: 'PATCH', body: { LastName: 'Updated' } }]);
  } finally { await signOut(); globalThis.fetch = before; }
});
