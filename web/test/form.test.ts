import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { parentPrefill } from '../src/records/form.ts';
import { reactive } from 'vue';
import { actionAnnouncement } from '../src/app/announcements.ts';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import type { Description, Field } from '../src/api.ts';
const id = '001000000000001AAA';
const field = (name: string, extra: Partial<Field> = {}): Field => ({ name, type: 'string', length: 80, nillable: true, createable: true, updateable: true, ...extra });
const description: Description = { name: 'Child__c', fields: [field('Name', { nillable: false }), field('Parent__c', { type: 'reference', referenceTo: ['Thing__c'] }), field('OwnerId', { type: 'reference', nillable: false, defaultedOnCreate: true }), field('Locked', { createable: false, updateable: false }), field('Absent'), field('Amount', { type: 'currency', precision: 18, scale: 2 }), field('Multi', { type: 'multipicklist' })] };
test('parent prefill accepts only a createable reference with a 15 or 18 character ID', () => {
  assert.deepEqual(parentPrefill(`Parent__c:${id}`, description), { Parent__c: id });
  const contactDescribe = { name: 'Contact', fields: [field('AccountId', { type: 'reference' })] };
  assert.deepEqual(parentPrefill(`AccountId:${id}`, contactDescribe), { AccountId: id });
  assert.deepEqual(parentPrefill(`Parent__c:${id.slice(0, 15)}`, description), { Parent__c: id.slice(0, 15) });
  for (const query of [`Unknown:${id}`, `Name:${id}`, 'Parent__c:bad', `Parent__c:${id.slice(0, 16)}`, `Parent__c:${id}:extra`, `Parent__c:${"'".repeat(18)}`, '', `?parent=Parent__c:${id}`]) assert.equal(parentPrefill(query, description), null, query);
  assert.equal(parentPrefill(`Parent__c:${id}`, { ...description, fields: [field('Parent__c', { type: 'reference', createable: false })] }), null);
});
const fetchBefore = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = fetchBefore; });
async function setup(handler?: (url: string, init?: RequestInit) => Response | undefined | Promise<Response | undefined>, editSections = true) {
  const queries: string[] = [];
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    const handled = await handler?.(url, init); if (handled) return handled;
    if (url.endsWith('/describe/layouts')) {
      const section = { heading: 'Edit fields', columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: ['Name', 'Parent__c', 'OwnerId', 'Locked', 'Amount', 'Multi', 'Secret'].map(value => ({ type: 'Field', value })) }] }] };
      return Response.json({ layouts: [{ detailLayoutSections: [section], ...(editSections ? { editLayoutSections: [{ ...section, heading: 'Preferred' }] } : {}) }] });
    }
    if (url.endsWith('/describe')) return Response.json(description);
    if (url.includes('FROM Organization')) return Response.json({ records: [{ DefaultCurrencyIsoCode: 'EUR' }] });
    if (url.includes('/query')) { queries.push(url); return Response.json({ records: [{ Id: id, Name: 'Parent' }] }); }
    return Response.json({ Id: id, Name: 'Original', Locked: 'Read only', Amount: '1234567890123456.79', Multi: 'A;B' });
  };
  await bootstrap(); return queries;
}
test('create loads edit layout, prefill and 200 lookup options; saves only visible createable fields and preserves server defaults', async () => {
  let body = '', method = '', path = '';
  const queries = await setup((url, init) => { if (init?.method === 'POST') { path = url; method = init.method; body = String(init.body); return Response.json({ id }); } });
  const state = new FormState(); await state.open('Child__c', '', `Parent__c:${id}`);
  assert.equal(state.sections[0]?.heading, 'Preferred'); assert.equal(state.currency, 'EUR'); assert.equal(state.values.Parent__c, id);
  assert.equal(state.dirty, false); assert.equal(state.fields.some(f => f.name === 'Secret' || f.name === 'Absent'), false);
  assert.ok(queries.some(q => q.includes('LIMIT 200'))); assert.equal(state.lookupOptions.Parent__c[0]?.name, 'Parent');
  state.values.Name = 'Created'; state.values.Locked = 'Attack'; state.values.Absent = 'Attack'; state.values.Amount = '1234567890123456.79';
  assert.equal(state.dirty, true); assert.equal(await state.save(), id);
  assert.equal(actionAnnouncement.value, 'a11y.saved');
  assert.equal(path, '/services/data/v65.0/sobjects/Child__c'); assert.equal(method, 'POST');
  assert.match(body, /"Amount":1234567890123456.79/);
  assert.deepEqual(JSON.parse(body), { Name: 'Created', Parent__c: id, Amount: 1234567890123456.79, Multi: null });
  assert.equal(state.dirty, false);
});
test('edit uses describe flags alone, sends changed fields only and retains untouched exact numbers', async () => {
  let body = '';
  await setup((_url, init) => { if (init?.method === 'PATCH') { body = String(init.body); return new Response(null, { status: 204 }); } }, false);
  const state = new FormState(); await state.open('Child__c', id);
  assert.equal(state.sections[0]?.heading, 'Edit fields'); assert.equal(state.values.Amount, '1234567890123456.79');
  state.values.Name = 'Changed'; state.values.Locked = 'Attack';
  assert.equal(await state.save(), id); assert.deepEqual(JSON.parse(body), { Name: 'Changed' });
});
test('server field errors attach to writable visible fields; other errors remain at the top and draft stays dirty', async () => {
  let fields = ['Name', 'Parent__c'];
  await setup((_url, init) => init?.method === 'POST' ? Response.json([{ errorCode: 'INVALID_FIELD', fields, message: 'private' }], { status: 400 }) : undefined);
  const state = new FormState(); await state.open('Child__c'); state.values.Name = 'Draft';
  assert.equal(await state.save(), null); assert.deepEqual(state.fieldErrors, { Name: 'INVALID_FIELD', Parent__c: 'INVALID_FIELD' }); assert.equal(state.error, ''); assert.equal(state.dirty, true);
  assert.equal(state.errorCount, 2);
  fields = ['Secret']; await state.save(); assert.equal(state.error, 'INVALID_FIELD'); assert.deepEqual(state.fieldErrors, {}); assert.equal(state.errorCount, 1);
});
test('404 is not-found; failed lookup queries retain manual entry; late loads cannot overwrite another form', async () => {
  await setup(url => url.endsWith('/'+id) ? Response.json([{ errorCode: 'NOT_FOUND' }], { status: 404 }) : undefined);
  const state = new FormState(); await state.open('Child__c', id); assert.equal(state.notFound, true);
  let release!: (r: Response) => void;
  await setup(url => url.endsWith('/'+id) ? new Promise<Response>(r => { release = r; }) : url.includes('LIMIT 200') ? new Response(null, { status: 403 }) : undefined);
  const first = state.open('Child__c', id); while (!release) await new Promise(r => setImmediate(r));
  await state.open('Child__c'); release(Response.json({ Name: 'Stale' })); await first;
  assert.equal(state.id, ''); assert.equal(state.values.Name, ''); assert.deepEqual(state.lookupOptions.Parent__c, []);
});

test('form state supports Vue reactive values when taking draft snapshots', async () => {
  await setup(); const state = reactive(new FormState()); await state.open('Child__c');
  assert.equal(state.error, ''); state.values.Name = 'Draft'; assert.equal(state.dirty, true);
});

test('read-only record save is localized and announced without discarding the dirty draft', async () => {
  await setup((_url, init) => init?.method === 'PATCH' ? Response.json([{ errorCode: 'INSUFFICIENT_ACCESS_OR_READONLY', message: 'private' }], { status: 403 }) : undefined);
  const state = new FormState(); await state.open('Child__c', id); state.values.Name = 'Unsaved draft';
  assert.equal(await state.save(), null);
  assert.equal(state.error, 'record.editDenied'); assert.equal(actionAnnouncement.value, 'record.editDenied');
  assert.equal(state.dirty, true); assert.equal(state.values.Name, 'Unsaved draft'); assert.equal(state.id, id);
});

test('the opportunity form leaves SyncedQuoteId read-only', () => {
  const state = new FormState();
  state.object = 'Opportunity';
  const lookup = field('SyncedQuoteId', { type: 'reference', createable: true, updateable: true });
  for (state.id of ['', id]) assert.equal(state.writable(lookup), false);
});
