import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { LeadConvertState } from '../src/records/lead-convert-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
const original = globalThis.fetch;
export const statuses = [
  { ApiName: 'done2', MasterLabel: 'Done later', SortOrder: 8, IsConverted: true, IsDefault: false },
  { ApiName: 'fresh', MasterLabel: 'Fresh', SortOrder: 1, IsConverted: false, IsDefault: true },
  { ApiName: 'done', MasterLabel: 'Done', SortOrder: 3, IsConverted: true, IsDefault: false },
];
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; });
async function setup(opportunity = true, handler?: (url: string, init?: RequestInit) => Response | undefined | Promise<Response | undefined>) {
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'token', expiresIn: 300, user: { id: 'current-user' } });
    const response = await handler?.(url, init); if (response) return response;
    if (url.endsWith('/permissions')) return Response.json({ convertLeads: true });
    if (url.endsWith('/describe')) return Response.json({ name: 'Lead', updateable: true, createable: !url.includes('Opportunity') || opportunity, fields: [] });
    if (url.includes('FROM LeadStatus')) return Response.json({ records: statuses });
    if (url.includes('/query')) return Response.json({ records: [] });
    return Response.json({ Company: 'Example company', IsConverted: false });
  };
  await bootstrap();
}
test('conversion defaults use Company, current user and first converted status by SortOrder', async () => {
  await setup(); const state = new LeadConvertState(); await state.load('lead');
  assert.equal(state.accountName, 'Example company'); assert.equal(state.opportunityName, 'Example company');
  assert.equal(state.ownerId, 'current-user'); assert.equal(state.convertedStatus, 'done');
  assert.deepEqual(state.convertedStatuses.map(s => s.ApiName), ['done', 'done2']);
  assert.equal(state.showOpportunity, true); assert.equal(state.body().doNotCreateOpportunity, false);
  state.doNotCreateOpportunity = true; assert.equal(state.showOpportunity, false); assert.equal(state.body().doNotCreateOpportunity, true);
});
test('single converted status defaults and unavailable Opportunity forces no opportunity', async () => {
  await setup(false, url => url.includes('FROM LeadStatus') ? Response.json({ records: [statuses[2]] }) : undefined);
  const state = new LeadConvertState(); await state.load('lead');
  assert.equal(state.convertedStatus, 'done'); assert.equal(state.showOpportunity, false); assert.equal(state.body().doNotCreateOpportunity, true);
});
test('existing contact requires an account and changing account clears contact', async () => {
  await setup(); const state = new LeadConvertState(); await state.load('lead');
  state.contactId = 'contact'; assert.equal(state.contactId, '');
  state.accountId = 'account'; state.contactId = 'contact'; assert.equal(state.body().contactId, 'contact');
  state.accountId = ''; assert.equal(state.contactId, ''); assert.equal(state.body().contactId, '');
});
test('server errors retain their verbatim message', async () => {
  await setup(true, (url, init) => init?.method === 'POST' ? Response.json([{ errorCode: 'INVALID_STATUS', message: 'Exact server message.' }], { status: 400 }) : undefined);
  const state = new LeadConvertState(); await state.load('lead'); await assert.rejects(state.submit());
  assert.equal(state.error, 'Exact server message.');
});
test('stale submit cannot overwrite a new load and result', async () => {
  let finish!: (r: Response) => void; let posts = 0;
  let started!: () => void; const ready = new Promise<void>(resolve => { started = resolve; });
  await setup(true, (_url, init) => init?.method === 'POST' ? (++posts === 1 ? new Promise(resolve => { finish = resolve; started(); }) : Response.json({ leadId: 'new', accountId: 'new-account', contactId: 'new-contact', opportunityId: null })) : undefined);
  const state = new LeadConvertState(); await state.load('old'); const pending = state.submit(); await ready;
  await state.load('new'); await state.submit(); finish(Response.json({ leadId: 'old', accountId: 'a', contactId: 'c', opportunityId: null })); await pending;
  assert.equal(state.result?.leadId, 'new'); assert.equal(state.leadId, 'new'); assert.equal(state.saving, false);
});

test('inactive converted statuses are excluded using the Lead Status describe picklist', async () => {
  await setup(true, url => url.endsWith('/sobjects/Lead/describe') ? Response.json({ name: 'Lead', fields: [
    { name: 'Status', picklistValues: [{ value: 'done', active: false }, { value: 'done2', active: true }] },
  ] }) : undefined);
  const state = new LeadConvertState(); await state.load('lead');
  assert.deepEqual(state.convertedStatuses.map(s => s.ApiName), ['done2']);
  assert.equal(state.convertedStatus, 'done2');
});
test('optional lookup suggestions do not keep a loaded conversion form disabled', async () => {
  let finish!: (r: Response) => void;
  let started!: () => void; const ready = new Promise<void>(resolve => { started = resolve; });
  await setup(true, url => url.includes('FROM Account') ? new Promise(resolve => { finish = resolve; started(); }) : undefined);
  const state = new LeadConvertState(); const pending = state.load('lead'); await ready;
  const loadingDuringSuggestions = state.loading; const canConvertDuringSuggestions = state.canConvert;
  finish(Response.json({ records: [] })); await pending;
  assert.equal(loadingDuringSuggestions, false); assert.equal(canConvertDuringSuggestions, true);
});
test('read-only lead refuses conversion and displays the refusal', async () => {
  await setup(true, url => url.endsWith('/Lead/describe') ? Response.json({ updateable: false, fields: [] }) : undefined);
  const state = new LeadConvertState(); await state.load('lead');
  assert.equal(state.canConvert, false);
  await assert.rejects(state.submit()); assert.equal(state.error, 'lead.unavailable');
});
test('load failure displays conversion unavailable', async () => {
  await setup(true, url => url.endsWith('/Contact/describe') ? new Response(null, { status: 403 }) : undefined);
  const state = new LeadConvertState(); await state.load('lead');
  assert.equal(state.error, 'lead.unavailable');
});
test('web default opportunity name respects the described length in Unicode characters', async () => {
  await setup(true, url => url.endsWith('/Opportunity/describe') ? Response.json({ createable: true, fields: [{ name: 'Name', length: 2 }] }) :
    url.endsWith('/Lead/lead') ? Response.json({ Company: '😀😀😀' }) : undefined);
  const state = new LeadConvertState(); await state.load('lead');
  assert.equal(state.body().opportunityName, '😀😀');
});
test('dirty reflects differences from the values right after load', async () => {
  await setup(); const state = new LeadConvertState(); await state.load('lead');
  assert.equal(state.dirty, false);
  state.opportunityName = 'Changed'; assert.equal(state.dirty, true);
  state.opportunityName = 'Example company'; assert.equal(state.dirty, false);
  state.doNotCreateOpportunity = true; assert.equal(state.dirty, true); state.doNotCreateOpportunity = false;
  state.accountId = 'account'; assert.equal(state.dirty, true); state.accountId = '';
  state.convertedStatus = 'done2'; assert.equal(state.dirty, true); state.convertedStatus = 'done';
  state.ownerId = 'other'; assert.equal(state.dirty, true); state.ownerId = 'current-user';
  assert.equal(state.dirty, false);
});
