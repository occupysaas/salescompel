import { test, afterEach, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { parentPrefill } from '../src/records/form.ts';
import { reactive, computed, nextTick } from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';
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

// RecordForm as a route modal: real template, router and route-modal host; fake elements stand in for the DOM.
async function mountForm(t: TestContext, path: string, props: Record<string, unknown>, posts: string[] = [], postError?: string) {
  const server = await startServer(t);
  const account: Description = { name: 'Account', label: 'Account', createable: true, fields: [field('Name', { nillable: false })] };
  globalThis.fetch = (async (path: string, init?: RequestInit) => {
    const url = String(path);
    if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'POST' && postError) return Response.json([{ errorCode: postError, message: 'private' }], { status: 400 });
    if (init?.method === 'POST') { posts.push(url); return Response.json({ id: 'new' + id.slice(3) }); }
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ editLayoutSections: [{ heading: 'Edit', columns: 1, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }] }] }] }] });
    if (url.endsWith('/describe')) return Response.json(account);
    return Response.json({ records: [] });
  }) as typeof fetch;
  const session = await server.ssrLoadModule('/src/session.ts');
  await session.bootstrap();
  t.after(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await session.signOut(); });
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const { appRoutes } = await server.ssrLoadModule('/src/app/routes.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as unknown, replaceState(state: unknown) { this.state = state; } } });
  for (const step of path.split(' ')) await router.push(step);
  // RecordForm guards `beforeunload` on window.
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  // Stands in for the RouterView, so onBeforeRouteLeave registers on this route's record.
  const record = router.currentRoute.value.matched.at(-1)!;
  const mounted = await mountSfc('/src/records/RecordForm.vue', props, t, server, app => { app.use(router); app.provide(matchedRouteKey, computed(() => record)); });
  t.after(() => { delete (globalThis as any).window; }); // after the unmount, which removes the listener
  for (let i = 0; i < 200 && !mounted.root.find('form').length; i++) await new Promise(r => setImmediate(r));
  const [modal, leave] = mounted.root.find('dialog') as [FakeElement, FakeElement];
  const form = mounted.root.find('form')[0]!;
  const footer = modal.find('footer')[0]!;
  const [cancel, save] = footer.find('button');
  const type = async (value: string) => { const input = form.find('input')[0]!; (input as any).value = value; input.dispatch('input'); await nextTick(); };
  const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r)); };
  return { ...mounted, server, router, record, modal, leave, form, cancel: cancel!, save: save!, type, settle };
}
const leaveButtons = (leave: FakeElement) => { const [, keep, discard] = leave.find('button'); return { keep: keep!, discard: discard! }; };

test('form modal: footer has Cancel then Save submitting the form', async t => {
  const { modal, form, cancel, save } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' });
  assert.match(String(modal.props.class), /\bsc-modal standard\b/);
  const h2 = modal.find('h2')[0]!;
  assert.equal(h2.children.map(n => n.text).join(''), 'editor.new Account');
  assert.equal(h2.find('bdi')[0]!.text, 'Account');
  assert.equal(cancel.text, 'action.cancel');
  assert.equal(save.text, 'action.save'); assert.equal(save.props.type, 'submit'); assert.equal(save.props.form, form.props.id);
});

test('form modal: with unsaved changes a leave guard asks through the modal; Keep editing gives false, Discard gives true', async t => {
  const { router, record, leave, type } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' });
  await type('Draft');
  const [guard] = [...record.leaveGuards] as unknown as (() => Promise<boolean>)[];
  const to = router.resolve('/o/Account'), from = router.currentRoute.value;
  let pending = (guard as any).call(undefined, to, from, () => {});
  await nextTick(); assert.equal(leave.open, true);
  await leaveButtons(leave).keep.props.onClick();
  assert.equal(await pending, false);
  pending = (guard as any).call(undefined, to, from, () => {});
  await nextTick(); assert.equal(leave.open, true);
  await leaveButtons(leave).discard.props.onClick();
  assert.equal(await pending, true);
  // The guard's own navigation goes ahead; the modal's close event starts none of its own.
  assert.equal(router.currentRoute.value.fullPath, '/o/Account/new');
});

test('form modal: a failed save shows the sentence for its error code', async t => {
  const { modal, form, type, settle } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' }, [], 'DUPLICATE_VALUE');
  await type('Created');
  await form.props.onSubmit({ preventDefault() {} }); await settle();
  const alert = modal.find('p').find(p => p.props.role === 'alert')!;
  const [message, code] = alert.find('bdi');
  assert.equal(message!.text, 'error.DUPLICATE_VALUE');
  assert.equal(code, undefined);
});

test('form modal: a duplicate alert lists the records and Save anyway sends the record again', async t => {
  const { root, router, form, type, settle } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' });
  const headers: string[] = [];
  const fetchForm = globalThis.fetch;
  const found = (allowSave: boolean) => [{ errorCode: 'DUPLICATES_DETECTED', message: 'Use one of these records?', duplicateResult: { allowSave, errorMessage: 'Use one of these records?',
    matchResults: [{ entityType: 'Account', matchRecords: [{ record: { attributes: { type: 'Account' }, Id: '001000000000001AAA', Name: 'Existing' } }] }] } }];
  let allow = true;
  globalThis.fetch = (async (input: string, init?: RequestInit) => {
    if (init?.method !== 'POST') return fetchForm(input, init);
    const header = (init.headers as Record<string, string>)['Sforce-Duplicate-Rule-Header']!;
    headers.push(header);
    return header.startsWith('allowSave=true') ? Response.json({ id: '001000000000002AAA' }) : Response.json(found(allow), { status: 400 });
  }) as typeof fetch;
  const dialog = () => root.find('dialog')[2]!;
  const buttons = () => dialog().find('footer')[0]!.find('button');
  await type('Existing');
  // Go back keeps the form and saves nothing.
  const first = form.props.onSubmit({ preventDefault() {} }); await settle();
  assert.equal(dialog().open, true);
  assert.deepEqual(dialog().find('p').map(p => p.text || p.find('bdi')[0]?.text), ['Use one of these records?', 'form.duplicatesHint']);
  const link = dialog().find('a')[0]!;
  assert.equal(link.props.href, '/r/Account/001000000000001AAA'); assert.equal(link.props.target, '_blank'); assert.equal(link.find('bdi')[0]!.text, 'Existing');
  assert.deepEqual(buttons().map(b => b.text), ['form.duplicatesBack', 'form.saveAnyway']);
  await buttons()[0]!.props.onClick(); await first; await settle();
  assert.deepEqual(headers, ['allowSave=false; includeRecordDetails=true']);
  assert.equal(router.currentRoute.value.fullPath, '/o/Account/new');
  // A blocking rule offers no way to save.
  allow = false;
  const blocked = form.props.onSubmit({ preventDefault() {} }); await settle();
  assert.deepEqual(buttons().map(b => b.text), ['form.duplicatesBack']);
  assert.equal(dialog().find('p').at(-1)!.text, 'form.duplicatesBlocked');
  await buttons()[0]!.props.onClick(); await blocked; await settle();
  // Save anyway accepts the alert.
  allow = true;
  const second = form.props.onSubmit({ preventDefault() {} }); await settle();
  await buttons()[1]!.props.onClick(); await second; await settle();
  assert.equal(headers.at(-1), 'allowSave=true; includeRecordDetails=true');
  assert.equal(router.currentRoute.value.fullPath, '/r/Account/001000000000002AAA');
});

test('form modal: an unknown error code shows the generic message with the code isolated', async t => {
  const { modal, form, type, settle } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' }, [], 'BRAND_NEW_CODE');
  await type('Created');
  await form.props.onSubmit({ preventDefault() {} }); await settle();
  const alert = modal.find('p').find(p => p.props.role === 'alert')!;
  const [message, code] = alert.find('bdi');
  assert.equal(message!.text, 'error.unknown');
  assert.equal(code!.text, 'BRAND_NEW_CODE'); assert.equal(code!.props.dir, 'ltr');
});

test('form modal: Cancel closes without asking even with unsaved changes', async t => {
  const { router, leave, cancel, type, settle } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' });
  await type('Draft');
  cancel.props.onClick(); await settle();
  assert.equal(leave.open, false);
  assert.equal(router.currentRoute.value.fullPath, '/o/Account');
});

test('form modal: Save over a detail closes back to it', async t => {
  const posts: string[] = [];
  const { router, form, type, settle } = await mountForm(t, `/o/Account /r/Account/${id} /o/Account/new`, { object: 'Account' }, posts);
  await type('Created');
  await form.props.onSubmit({ preventDefault() {} }); await settle();
  assert.equal(posts.length, 1);
  assert.equal(router.currentRoute.value.fullPath, `/r/Account/${id}`);
});

test('form modal: Save over a page replaces the form with the new record', async t => {
  const { router, form, type, settle } = await mountForm(t, '/o/Account /o/Account/new', { object: 'Account' });
  await type('Created');
  await form.props.onSubmit({ preventDefault() {} }); await settle();
  assert.equal(router.currentRoute.value.fullPath, `/r/Account/new${id.slice(3)}`);
  router.back(); await settle();
  assert.equal(router.currentRoute.value.fullPath, '/o/Account');
});

for (const action of ['task', 'call', 'event']) test(`saving a new ${action} refreshes the parent activity list`, async t => {
  const object = action === 'event' ? 'Event' : 'Task';
  const posts: string[] = [];
  const detail = `/r/Account/${id}`;
  const path = `${detail} /o/${object}/new?activity=${action}&parent=WhatId:${id}&parentObject=Account`;
  const { server, router, form, type, settle } = await mountForm(t, path, { object }, posts);
  const fetchForm = globalThis.fetch;
  globalThis.fetch = async (input, init) => {
    const url = decodeURIComponent(String(input));
    if (url.endsWith('/storedFields')) return Response.json({ storedFields: [] });
    if (url.includes(`FROM ${object} WHERE`)) return Response.json({ records: posts.length
      ? [{ Id: 'new' + id.slice(3), Subject: 'Created activity', IsClosed: action === 'call' }] : [] });
    return fetchForm(input, init);
  };
  await t.test('the saved row appears on the open record page', async pageTest => {
    const parent = await mountSfc('/src/records/RecordPage.vue', { object: 'Account', id }, pageTest, server, app => app.use(router));
    await settle();
    const subject = () => parent.root.find('bdi').filter(el => el.text === 'Created activity');
    assert.equal(parent.root.find('h3').filter(el => el.text === 'activity.open').length, 1);
    assert.equal(subject().length, 0);
    await type('Created activity');
    await form.props.onSubmit({ preventDefault() {} });
    await settle();
    assert.equal(posts.length, 1);
    assert.equal(router.currentRoute.value.path, detail);
    assert.equal(subject().length, 1);
  });
});

test('record suggestions search the described name field beyond the first page with literal input', async () => {
  const queries = await setup(url => {
    if (url.endsWith('/Ticket__c/describe')) return Response.json({
      name: 'Ticket__c', fields: [field('Subject__c', { nameField: true })],
    });
    if (url.includes('FROM Ticket__c WHERE')) {
      queries.push(url);
      return Response.json({ records: [{ Id: id, Subject__c: 'Ticket title' }] });
    }
  });
  const { lookupOptions } = await import('../src/records/lookup-options.ts');
  assert.deepEqual(await lookupOptions('Ticket__c', String.raw`O'Neil_50%\x`), [{ id, name: 'Ticket title' }]);
  assert.ok(queries[0]?.endsWith(String.raw`SELECT Id,Subject__c FROM Ticket__c WHERE Subject__c LIKE '%O\'Neil\_50\%\\x%' ORDER BY Subject__c LIMIT 25`));
});
