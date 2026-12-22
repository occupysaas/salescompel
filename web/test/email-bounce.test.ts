// A bounced address among an email's recipients (Plan 80, D80-12): the rules, the dialog's warning, and the record
// form that blanks the bounce fields when Email changes.
import test, { afterEach } from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { addresses, bounceOf, bounceWarning, clearBounce, clearPersonBounce, personBounceOf, type Bounce } from '../src/records/bounce-state.ts';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import type { Description, Field } from '../src/api.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const id = '003000000000001AAA';
const ada: Bounce = { email: 'Ada@Example.com', date: '2026-12-01T10:00:00.000Z', reason: '550 5.1.1 unknown user', canClear: true };
const none = { to: '', cc: '', bcc: '' };

test('addresses splits on commas and semicolons, trims and lower-cases', () => {
  assert.deepEqual(addresses(' A@x.com, b@X.com;;c@x.com ;'), ['a@x.com', 'b@x.com', 'c@x.com']);
  assert.deepEqual(addresses(''), []);
});

test('the warning shows while the bounced address is in To, Cc or Bcc, in any letter case', () => {
  for (const recipients of [{ ...none, to: 'ada@example.com' }, { ...none, cc: 'ada@example.com' }, { ...none, bcc: 'ada@example.com' }, { ...none, to: 'x@example.com, ADA@EXAMPLE.COM' }, { ...none, cc: 'x@example.com;ada@example.com' }]) {
    assert.deepEqual(bounceWarning(ada, recipients, ''), { address: 'Ada@Example.com', date: ada.date, reason: ada.reason, byTemplate: false, canConfirm: true }, JSON.stringify(recipients));
  }
  assert.equal(bounceWarning(ada, { ...none, to: 'other@example.com' }, ''), null);
  assert.equal(bounceWarning(ada, { ...none, to: 'ada@example.com.au' }, ''), null, 'a longer address is another one');
  assert.equal(bounceWarning(null, { ...none, to: 'ada@example.com' }, 'ada@example.com'), null);
});

test('the address a template adds counts as well, and says so', () => {
  assert.equal(bounceWarning(ada, none, 'ada@example.com')?.byTemplate, true);
  assert.equal(bounceWarning(ada, { ...none, to: 'other@example.com' }, 'ADA@example.com')?.byTemplate, true);
  assert.equal(bounceWarning(ada, { ...none, to: 'ada@example.com' }, 'ada@example.com')?.byTemplate, false, 'typed as well');
  assert.equal(bounceWarning(ada, none, 'other@example.com'), null);
  assert.equal(bounceWarning({ ...ada, canClear: false }, none, 'ada@example.com')?.canConfirm, false);
});

test('bounceOf reads a Contact’s or Lead’s bounce, and whether both fields can be cleared', () => {
  const both = [{ name: 'EmailBouncedDate', updateable: true }, { name: 'EmailBouncedReason', updateable: true }];
  const record = { Email: 'ada@example.com', EmailBouncedDate: '2026-12-01T10:00:00.000Z', EmailBouncedReason: '550' };
  assert.equal(bounceOf('Account', record, both), null);
  assert.equal(bounceOf('Contact', { ...record, EmailBouncedDate: null }, both), null);
  assert.equal(bounceOf('Contact', { ...record, Email: '' }, both), null);
  assert.deepEqual(bounceOf('Contact', record, both), { email: 'ada@example.com', date: record.EmailBouncedDate, reason: '550', canClear: true });
  assert.equal(bounceOf('Lead', record, both)?.canClear, true);
  assert.equal(bounceOf('Lead', record, [both[0]!, { name: 'EmailBouncedReason', updateable: false }])?.canClear, false);
  assert.equal(bounceOf('Contact', record, [both[1]!])?.canClear, false);
  assert.deepEqual(clearBounce, { EmailBouncedDate: null, EmailBouncedReason: null });
});

test('personBounceOf reads the person contact’s bounce; only a user who may update both Account mirrors clears it', () => {
  const mirrors = [{ name: 'PersonEmailBouncedDate', updateable: true }, { name: 'PersonEmailBouncedReason', updateable: true }];
  const contact = { Email: 'ada@example.com', EmailBouncedDate: '2026-12-01T10:00:00.000Z', EmailBouncedReason: '550' };
  assert.deepEqual(personBounceOf(contact, mirrors), { email: 'ada@example.com', date: contact.EmailBouncedDate, reason: '550', canClear: true, clear: clearPersonBounce });
  assert.deepEqual(clearPersonBounce, { PersonEmailBouncedDate: null, PersonEmailBouncedReason: null });
  assert.equal(personBounceOf(null, mirrors), null);
  assert.equal(personBounceOf({ ...contact, EmailBouncedDate: null }, mirrors), null);
  assert.equal(personBounceOf({ ...contact, Email: '' }, mirrors), null);
  // G80-29: without field permissions on the mirrors, describe lists them as not updateable, or not at all.
  assert.equal(personBounceOf(contact, [])?.canClear, false);
  assert.equal(personBounceOf(contact, [mirrors[0]!, { name: 'PersonEmailBouncedReason', updateable: false }])?.canClear, false);
  // The Contact's own fields on an Account description say nothing about the mirrors.
  assert.equal(personBounceOf(contact, [{ name: 'EmailBouncedDate', updateable: true }, { name: 'EmailBouncedReason', updateable: true }])?.canClear, false);
});

// The dialog, mounted with a bounced Contact.
const templates = [{ Id: '00X000000000001AAA', Name: 'Welcome', FolderName: 'Sales', Subject: 'Hi' }];
const settle = () => new Promise(resolve => setImmediate(resolve));
const flush = async () => { for (let i = 0; i < 6; i++) await settle(); await Vue.nextTick(); };
const text = (el: FakeElement): string => el.text + el.children.map(text).join('');
async function mount(t: Parameters<typeof mountSfc>[2], bounce: Bounce, patch: () => Response = () => new Response(null, { status: 204 }), extra: Record<string, unknown> = {}) {
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const saved = globalThis.fetch;
  const patches: { path: string; body: string }[] = [], sends: unknown[] = [];
  globalThis.fetch = async (path, init) => {
    const p = String(path);
    if (p.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: {} });
    if (p.includes('/query?q=')) return Response.json({ records: decodeURIComponent(p).includes('FROM EmailTemplate') ? templates : [] });
    if (init?.method === 'PATCH') { patches.push({ path: p.split('/services/data/v65.0/')[1]!, body: String(init.body) }); return patch(); }
    sends.push(JSON.parse(String(init?.body)));
    return Response.json([{ actionName: 'emailSimple', errors: null, isSuccess: true }]);
  };
  t.after(() => { session.endSession(); globalThis.fetch = saved; });
  await session.bootstrap();
  const exposed = Vue.ref<{ open(): void }>();
  const mounted = await mountSfc('/src/records/EmailDialog.vue', { ref: exposed, object: 'Contact', id, email: 'ada@example.com', bounce, ...extra }, t, server);
  const dialog = mounted.root.find('dialog')[0]!;
  const field = (name: string) => {
    const label = dialog.find('label').find(l => l.text === 'email.' + name)!;
    return dialog.findAll(el => el.props.id === label.props.for && el.tag !== 'label')[0]!;
  };
  const type = async (name: string, value: string) => { const el = field(name); (el as any).value = value; el.props.onInput({ target: el }); await Vue.nextTick(); };
  const block = () => dialog.findAll(el => el.props['data-bounce'] !== undefined)[0];
  const button = (label: string) => dialog.find('button').find(b => b.text === label);
  const sendButton = () => dialog.find('footer')[0]!.find('button')[1]!;
  const submit = async () => { dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); };
  exposed.value!.open(); await flush();
  const announced = () => text(dialog.findAll(el => el.props['data-announce'] !== undefined)[0]!);
  return { dialog, field, type, block, button, sendButton, submit, patches, sends, focused: mounted.focused, announced, choose: async (value: string) => { dialog.find('select')[0]!.props.onChange({ target: { value } }); await Vue.nextTick(); } };
}
const shown: Bounce = { email: 'ada@example.com', date: '2026-12-01T10:00:00.000Z', reason: '<img src=x onerror=1>', canClear: true };

test('a bounced recipient shows an alert with the reason as text and keeps Send off until the address is confirmed', async t => {
  const m = await mount(t, shown);
  const block = m.block()!;
  assert.ok(block, 'the warning shows');
  assert.equal(block.props.role, 'alert');
  assert.ok(text(block).startsWith('email.bounce.title'), 'a word says what it is, not colour alone');
  assert.ok(block.find('bdi').some(b => text(b) === '<img src=x onerror=1>'), 'the reason is text inside bdi');
  assert.equal(m.dialog.find('img').length, 0, 'no markup is rendered');
  assert.equal(m.sendButton().props.disabled, true);
  await m.submit();
  assert.deepEqual(m.sends, [], 'a submit sends nothing while the warning shows');
  await m.button('email.bounce.confirm')!.props.onClick(); await flush();
  assert.deepEqual(m.patches, [{ path: `sobjects/Contact/${id}`, body: '{"EmailBouncedDate":null,"EmailBouncedReason":null}' }]);
  assert.equal(m.block(), undefined);
  assert.equal(m.sendButton().props.disabled, false);
});

test('taking the address out ends the warning; adding it to Cc brings it back', async t => {
  const m = await mount(t, shown);
  await m.type('to', 'other@example.com');
  assert.equal(m.block(), undefined);
  assert.equal(m.sendButton().props.disabled, false);
  await m.type('cc', 'ADA@example.com');
  assert.ok(m.block());
  assert.equal(m.sendButton().props.disabled, true);
});

test('with a template chosen, changing or emptying To keeps the warning until the template is removed', async t => {
  const m = await mount(t, shown);
  await m.choose(templates[0]!.Id);
  await m.type('to', 'other@example.com');
  assert.ok(m.block(), 'the template still adds the address');
  assert.ok(text(m.block()!).includes('email.bounce.byTemplate'));
  assert.equal(m.sendButton().props.disabled, true);
  await m.type('to', '');
  assert.ok(text(m.block()!).includes('email.bounce.byTemplate'));
  assert.equal(m.sendButton().props.disabled, true);
  await m.type('to', 'other@example.com');
  await m.button('email.removeTemplate')!.props.onClick(); await Vue.nextTick();
  assert.equal(m.block(), undefined);
  assert.equal(m.sendButton().props.disabled, false);
});

test('a user who can’t clear the fields sees the warning without a confirm button', async t => {
  const m = await mount(t, { ...shown, canClear: false });
  assert.ok(m.block());
  assert.equal(m.button('email.bounce.confirm'), undefined);
  assert.ok(text(m.block()!).includes('email.bounce.noAccess'));
  assert.equal(m.sendButton().props.disabled, true);
});

test('a refused confirmation shows its error in the warning and leaves Send off', async t => {
  const m = await mount(t, shown, () => Response.json([{ errorCode: 'INSUFFICIENT_ACCESS_OR_READONLY', message: 'No' }], { status: 403 }));
  await m.button('email.bounce.confirm')!.props.onClick(); await flush();
  assert.equal(m.patches.length, 1);
  const inner = m.block()!.findAll(el => el.props.role === 'alert');
  assert.equal(inner.length, 1);
  assert.notEqual(text(inner[0]!).trim(), '');
  assert.equal(m.sendButton().props.disabled, true);
});

test('with a bounced record the dialog opens on To, not on the confirm button, so a keypress clears nothing', async t => {
  const m = await mount(t, shown);
  assert.ok(m.button('email.bounce.confirm'), 'the confirm button comes first in the dialog');
  assert.equal(m.focused(), m.field('to'));
  assert.notEqual(m.focused(), m.button('email.bounce.confirm'));
  assert.deepEqual(m.patches, []);
});

test('a confirmation moves focus to To, says so in the dialog’s live region and tells the record view', async t => {
  const cleared = t.mock.fn();
  const m = await mount(t, shown, undefined, { onBounceCleared: cleared });
  const region = m.dialog.findAll(el => el.props['data-announce'] !== undefined);
  assert.equal(region.length, 1, 'the live region is there before anything is said');
  assert.equal(region[0]!.props.role, 'status');
  assert.equal(m.announced(), '');
  const confirm = m.button('email.bounce.confirm')!;
  confirm.focus();
  await confirm.props.onClick(); await flush();
  assert.equal(m.block(), undefined, 'the warning and its button are gone');
  assert.equal(m.focused(), m.field('to'));
  assert.equal(m.announced(), 'email.bounce.confirmed');
  assert.equal(cleared.mock.callCount(), 1);
});

test('a refused confirmation tells the record view nothing and keeps focus where it was', async t => {
  const cleared = t.mock.fn();
  const m = await mount(t, shown, () => Response.json([{ errorCode: 'INSUFFICIENT_ACCESS_OR_READONLY', message: 'No' }], { status: 403 }), { onBounceCleared: cleared });
  const confirm = m.button('email.bounce.confirm')!;
  confirm.focus();
  await confirm.props.onClick(); await flush();
  assert.equal(cleared.mock.callCount(), 0);
  assert.equal(m.focused(), confirm);
  assert.equal(m.announced(), '');
});

// The record form.
const field = (name: string, extra: Partial<Field> = {}): Field => ({ name, type: 'string', length: 80, nillable: true, createable: true, updateable: true, ...extra });
const person = (object: string, reasonUpdateable = true): Description => ({ name: object, fields: [field('LastName', { nillable: false }), field('Email', { type: 'email' }),
  field('EmailBouncedDate', { type: 'datetime' }), field('EmailBouncedReason', { length: 255, updateable: reasonUpdateable })] });
const fetchBefore = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = fetchBefore; });
async function form(object: string, description: Description) {
  const posted: Record<string, unknown>[] = [];
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/defaultValues')) return Response.json({ defaultValues: {} });
    if (url.endsWith('/describe/layouts')) {
      const section = { heading: 'Edit', columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: ['LastName', 'Email'].map(value => ({ type: 'Field', value })) }] }] };
      return Response.json({ layouts: [{ detailLayoutSections: [section], editLayoutSections: [section] }] });
    }
    if (url.endsWith('/describe')) return Response.json(description);
    if (url.includes('FROM Organization')) return Response.json({ records: [{ DefaultCurrencyIsoCode: 'USD' }] });
    if (url.includes('/query')) return Response.json({ records: [] });
    if (url.includes('assignmentRules')) return Response.json(null);
    if (init?.method === 'POST' || init?.method === 'PATCH') { posted.push(JSON.parse(String(init.body))); return init.method === 'POST' ? Response.json({ id }) : new Response(null, { status: 204 }); }
    return Response.json({ Id: id, LastName: 'Lovelace', Email: 'ada@example.com', EmailBouncedDate: '2026-12-01T10:00:00.000Z', EmailBouncedReason: '550' });
  };
  await bootstrap();
  const state = new FormState();
  return { state, posted, edit: () => state.open(object, id), create: () => state.open(object) };
}

for (const object of ['Contact', 'Lead']) {
  test(`a ${object} edit that changes Email blanks both bounce fields`, async () => {
    const f = await form(object, person(object)); await f.edit();
    f.state.input('Email', 'new@example.com');
    assert.ok(await f.state.save());
    assert.deepEqual(f.posted, [{ Email: 'new@example.com', EmailBouncedDate: null, EmailBouncedReason: null }]);
  });
}

test('an edit that leaves Email alone sends no bounce fields', async () => {
  const f = await form('Contact', person('Contact')); await f.edit();
  f.state.input('LastName', 'Byron');
  assert.ok(await f.state.save());
  assert.deepEqual(f.posted, [{ LastName: 'Byron' }]);
});

test('a user who can’t update both bounce fields changes only Email', async () => {
  const f = await form('Contact', person('Contact', false)); await f.edit();
  f.state.input('Email', 'new@example.com');
  assert.ok(await f.state.save());
  assert.deepEqual(f.posted, [{ Email: 'new@example.com' }]);
});

test('a new person gets no bounce fields', async () => {
  const created = await form('Contact', person('Contact')); await created.create();
  created.state.input('LastName', 'Lovelace'); created.state.input('Email', 'ada@example.com');
  assert.ok(await created.state.save());
  assert.equal(created.posted.length, 1);
  assert.ok(!('EmailBouncedDate' in created.posted[0]!) && !('EmailBouncedReason' in created.posted[0]!));
});

test('an object other than Contact or Lead gets no bounce fields', async () => {
  const account = await form('Account', person('Account')); await account.edit();
  account.state.input('Email', 'new@example.com');
  assert.ok(await account.state.save());
  assert.deepEqual(account.posted, [{ Email: 'new@example.com' }]);
});
