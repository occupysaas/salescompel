import test from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const id = '003000000000001AAA';
const QUERY = "SELECT Id, Name, FolderName, Subject FROM EmailTemplate WHERE IsActive = true AND UiType = 'Aloha' AND TemplateType IN ('text','html','custom') ORDER BY FolderName, Name";
const templates = [
  { Id: '00X000000000001AAA', Name: 'Welcome', FolderName: 'Sales', Subject: '<b>x</b>' },
  { Id: '00X000000000002AAA', Name: 'Follow up', FolderName: 'Sales', Subject: 'Hello {!Contact.FirstName}' },
  { Id: '00X000000000003AAA', Name: 'Renewal', FolderName: 'Service', Subject: 'Renewal' }];
const settle = () => new Promise(resolve => setImmediate(resolve));
const flush = async () => { for (let i = 0; i < 6; i++) await settle(); await Vue.nextTick(); };
const text = (el: FakeElement): string => el.text + el.children.map(text).join('');

async function mount(t: Parameters<typeof mountSfc>[2], object = 'Contact', templateReply?: () => Response) {
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const saved = globalThis.fetch;
  const queries: string[] = [], posts: { path: string; body: any }[] = [];
  globalThis.fetch = async (path, init) => {
    const p = String(path);
    if (p.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: {} });
    const q = /\/query\?q=(.*)$/.exec(p);
    if (q) {
      const soql = decodeURIComponent(q[1]!);
      queries.push(soql);
      if (soql.includes('FROM EmailTemplate')) return templateReply ? templateReply() : Response.json({ records: templates });
      return Response.json({ records: [] });
    }
    posts.push({ path: p, body: JSON.parse(String(init?.body)) });
    return Response.json([{ actionName: 'emailSimple', errors: null, isSuccess: true }]);
  };
  t.after(() => { session.endSession(); globalThis.fetch = saved; });
  await session.bootstrap();
  const exposed = Vue.ref<{ open(): void }>();
  const mounted = await mountSfc('/src/records/EmailDialog.vue', { ref: exposed, object, id, email: 'ada@example.com' }, t, server);
  const [dialog, leave] = mounted.root.find('dialog') as [FakeElement, FakeElement];
  const labels = () => dialog.find('label').map(l => l.text);
  const field = (name: string) => {
    const label = dialog.find('label').find(l => l.text === 'email.' + name);
    return label && dialog.findAll(el => el.props.id === label.props.for && el.tag !== 'label')[0];
  };
  const type = async (name: string, value: string) => { const el = field(name)!; (el as any).value = value; el.props.onInput({ target: el }); await Vue.nextTick(); };
  const select = () => dialog.find('select')[0];
  const choose = async (value: string) => { select()!.props.onChange({ target: { value } }); await Vue.nextTick(); };
  const button = (label: string) => dialog.find('button').find(b => b.text === label);
  const send = async () => { dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); };
  exposed.value!.open(); await flush();
  return { ...mounted, exposed, dialog, leave, labels, field, type, select, choose, button, send, queries, posts };
}

for (const object of ['Contact', 'Lead']) {
  test(`the template picker shows on ${object} and loads the templates once with the exact query`, async t => {
    const m = await mount(t, object);
    assert.ok(m.labels().includes('email.template'));
    const select = m.select()!;
    assert.equal(select.find('option')[0]!.text, 'email.noTemplate');
    assert.equal(select.find('option')[0]!.props.value, '');
    assert.deepEqual(select.find('optgroup').map(g => g.props.label), ['Sales', 'Service']);
    assert.deepEqual(select.find('option').slice(1).map(o => o.props.value), templates.map(r => r.Id));
    assert.deepEqual(m.queries.filter(q => q.includes('FROM EmailTemplate')), [QUERY]);
  });
}

test('the template picker is absent on Account, which queries no templates', async t => {
  const m = await mount(t, 'Account');
  assert.equal(m.select(), undefined);
  assert.ok(!m.labels().includes('email.template'));
  assert.equal(m.queries.filter(q => q.includes('FROM EmailTemplate')).length, 0);
  assert.ok(m.field('subject') && m.field('body'));
});

test('choosing a template replaces subject and body with its name and subject as text; removing restores the typed text', async t => {
  const m = await mount(t);
  await m.type('subject', 'Typed subject'); await m.type('body', 'Typed body');
  await m.choose(templates[0]!.Id);
  assert.equal(m.field('subject'), undefined);
  assert.equal(m.field('body'), undefined);
  const shown = text(m.dialog);
  assert.ok(shown.includes('Welcome'));
  assert.ok(shown.includes('<b>x</b>'), 'the subject shows as literal text');
  assert.equal(m.dialog.find('b').length, 0, 'no markup is rendered');
  assert.ok(shown.includes('email.templateNote'));
  await m.button('email.removeTemplate')!.props.onClick(); await Vue.nextTick();
  assert.equal(m.field('subject')!.props.value, 'Typed subject');
  assert.equal(m.field('body')!.props.value, 'Typed body');
  assert.equal(m.button('email.removeTemplate'), undefined);
  assert.ok(!text(m.dialog).includes('<b>x</b>'));
});

test('a chosen template makes the dialog dirty, and opening again resets it', async t => {
  const m = await mount(t);
  await m.choose(templates[1]!.Id);
  const x = m.dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  const pending = x.props.onClick(); await Vue.nextTick();
  assert.equal(m.leave.open, true, 'X asks before discarding a chosen template');
  const [, , discard] = m.leave.find('button');
  await discard!.props.onClick(); await pending;
  assert.equal(m.dialog.open, false);
  m.exposed.value!.open(); await flush();
  assert.equal(m.select()!.props.value, '');
  assert.ok(m.field('subject'), 'the subject input is back after reopening');
  assert.equal(m.queries.filter(q => q.includes('FROM EmailTemplate')).length, 2, 'loaded once per open');
});

test('the send carries emailTemplateId and no subject or body', async t => {
  const m = await mount(t);
  await m.type('subject', 'Not sent'); await m.type('body', 'Not sent either');
  await m.choose(templates[0]!.Id);
  await m.send();
  const sends = m.posts.filter(p => p.path.endsWith('actions/standard/emailSimple'));
  assert.equal(sends.length, 1);
  const input = sends[0]!.body.inputs[0];
  assert.equal(input.emailTemplateId, templates[0]!.Id);
  assert.ok(!('emailSubject' in input), 'no emailSubject key');
  assert.ok(!('emailBody' in input), 'no emailBody key');
  assert.equal(input.recipientId, id);
  assert.equal(m.dialog.open, false);
});

test('a failed template load says so and leaves the subject and body working', async t => {
  const m = await mount(t, 'Contact', () => Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 503 }));
  assert.ok(text(m.dialog).includes('email.templatesError'));
  await m.type('subject', 'Hi'); await m.type('body', 'Text');
  await m.send();
  const input = m.posts.find(p => p.path.endsWith('emailSimple'))!.body.inputs[0];
  assert.equal(input.emailSubject, 'Hi');
  assert.equal(input.emailBody, 'Text');
  assert.ok(!('emailTemplateId' in input));
});

test('a chosen template shows the record address as a fixed addressee, and Send works with To cleared', async t => {
  const m = await mount(t);
  const submit = () => m.dialog.find('footer')[0]!.find('button')[1]!;
  assert.ok(!text(m.dialog).includes('email.templateRecipient'), 'no fixed addressee without a template');
  await m.type('to', 'colleague@example.com');
  await m.choose(templates[0]!.Id);
  const fixed = m.dialog.findAll(el => el.text === 'email.templateRecipient')[0]!;
  assert.ok(fixed, 'the fixed addressee is shown');
  assert.ok(String(m.field('to')!.props['aria-describedby']).split(' ').includes(fixed.props.id), 'To is described by it');
  await m.type('to', '');
  assert.equal(submit().props.disabled, false, 'the record address alone is enough to send');
  await m.send();
  const input = m.posts.find(p => p.path.endsWith('emailSimple'))!.body.inputs[0];
  assert.equal(input.recipientId, id);
  assert.equal(input.emailAddresses, '');
});

test('removing the template removes the fixed addressee, and an empty To blocks Send again', async t => {
  const m = await mount(t);
  const submit = () => m.dialog.find('footer')[0]!.find('button')[1]!;
  await m.choose(templates[0]!.Id);
  await m.type('to', '');
  await m.button('email.removeTemplate')!.props.onClick(); await Vue.nextTick();
  assert.equal(m.dialog.findAll(el => el.text === 'email.templateRecipient').length, 0);
  assert.equal(submit().props.disabled, true);
});
