import test from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const id = '003000000000001AAA';
type Reply = () => Response | Promise<Response>;
async function mount(t: Parameters<typeof mountSfc>[2], reply: Reply, props: Record<string, unknown> = {}) {
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const saved = globalThis.fetch;
  const bodies: unknown[] = [];
  globalThis.fetch = async (path, init) => {
    if (String(path).endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: {} });
    bodies.push(JSON.parse(String(init?.body)));
    return reply();
  };
  t.after(() => { session.endSession(); globalThis.fetch = saved; });
  await session.bootstrap();
  const exposed = Vue.ref<{ open(): void }>();
  const sent = t.mock.fn();
  const mounted = await mountSfc('/src/records/EmailDialog.vue', { ref: exposed, object: 'Contact', id, email: 'ada@example.com', onSent: sent, ...props }, t, server);
  const [dialog, leave] = mounted.root.find('dialog') as [FakeElement, FakeElement];
  const x = dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  const field = (name: string) => {
    const label = dialog.find('label').find(l => l.text === 'email.' + name)!;
    return dialog.findAll(el => el.props.id === label.props.for && el.tag !== 'label')[0]!;
  };
  const type = async (name: string, value: string) => { const el = field(name); (el as any).value = value; el.props.onInput({ target: el }); await Vue.nextTick(); };
  const footer = () => dialog.find('footer')[0]!.find('button');
  return { ...mounted, exposed, dialog, leave, x, field, type, footer, bodies, sent };
}
const settle = () => new Promise(resolve => setImmediate(resolve));
const ok = () => Response.json([{ actionName: 'emailSimple', errors: null, isSuccess: true }]);

test('opens with focus on To, prefilled from the Contact, and Escape closes a clean dialog', async t => {
  const m = await mount(t, ok);
  m.exposed.value!.open(); await Vue.nextTick();
  assert.equal(m.dialog.open, true);
  assert.equal(m.focused(), m.field('to'));
  assert.equal(m.field('to').props.value, 'ada@example.com');
  for (const name of ['to', 'cc', 'bcc', 'subject', 'body']) assert.ok(m.field(name), name);
  assert.equal(m.field('body').tag, 'textarea');
  await m.dialog.props.onClick?.({ target: m.dialog });
  assert.equal(m.dialog.open, true, 'the backdrop does not close it');
  await m.dialog.props.onCancel({ preventDefault() {} }); await Vue.nextTick();
  assert.equal(m.leave.open, false);
  assert.equal(m.dialog.open, false);
});

test('typed text asks before X or Escape discard it; Cancel discards without asking', async t => {
  const m = await mount(t, ok);
  m.exposed.value!.open(); await m.type('subject', 'Hello');
  const pending = m.x.props.onClick(); await Vue.nextTick();
  assert.equal(m.leave.open, true);
  const [, keep, discard] = m.leave.find('button');
  await keep!.props.onClick(); await pending;
  assert.equal(m.dialog.open, true);
  const again = m.dialog.props.onCancel({ preventDefault() {} }); await Vue.nextTick();
  await discard!.props.onClick(); await again;
  assert.equal(m.dialog.open, false);
  m.exposed.value!.open(); await m.type('body', 'Draft');
  const [cancel] = m.footer();
  assert.equal(cancel!.text, 'action.cancel');
  await cancel!.props.onClick();
  assert.equal(m.leave.open, false);
  assert.equal(m.dialog.open, false);
});

test('Send is disabled while sending; success closes and reports sent', async t => {
  let answer!: (r: Response) => void;
  const m = await mount(t, () => new Promise<Response>(resolve => { answer = resolve; }));
  m.exposed.value!.open(); await m.type('subject', 'Hi'); await m.type('body', 'Text');
  assert.equal(m.footer()[1]!.props.type, 'submit');
  m.dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} });
  m.dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} });
  await Vue.nextTick(); await settle();
  assert.equal(m.footer()[1]!.props.disabled, true);
  assert.equal(m.x.props.disabled, true);
  answer(ok()); await settle(); await Vue.nextTick();
  assert.equal(m.bodies.length, 1, 'a double submit sends once');
  assert.deepEqual(m.bodies[0], { inputs: [{ emailAddresses: 'ada@example.com', ccRecipientAddressList: '', bccRecipientAddressList: '',
    emailSubject: 'Hi', emailBody: 'Text', logEmailOnSend: true, recipientId: id }] });
  assert.equal(m.dialog.open, false);
  assert.equal(m.sent.mock.callCount(), 1);
});

test('a refusal shows the server message inside the open dialog', async t => {
  const m = await mount(t, () => Response.json([{ actionName: 'emailSimple', isSuccess: false,
    errors: [{ statusCode: 'INVALID_EMAIL_ADDRESS', message: 'Invalid email address: nope', fields: [] }] }], { status: 400 }), { object: 'Account', email: '' });
  m.exposed.value!.open(); await Vue.nextTick();
  assert.equal(m.field('to').props.value, '');
  assert.equal(m.footer()[1]!.props.disabled, true, 'nothing to send to yet');
  await m.type('to', 'nope');
  await m.dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await settle(); await Vue.nextTick();
  assert.equal((m.bodies[0] as any).inputs[0].relatedRecordId, id);
  const [alert] = m.dialog.findAll(el => el.props.role === 'alert');
  assert.ok(alert);
  assert.equal(alert.find('bdi')[0]?.find('#text')[0]?.text ?? alert.find('bdi')[0]?.text, 'Invalid email address: nope');
  assert.equal(m.dialog.open, true);
  assert.equal(m.sent.mock.callCount(), 0);
});

for (const outcome of ['succeeds', 'fails'] as const) {
  test(`a refresh after sending keeps the rows with an inline spinner, then ${outcome === 'succeeds' ? 'shows the new rows' : 'replaces them with the error'}`, async t => {
    const server = await startServer(t);
    const session = await server.ssrLoadModule('/src/session.ts');
    const saved = globalThis.fetch;
    let sent = false, release!: () => void;
    const held = new Promise<void>(resolve => { release = resolve; });
    globalThis.fetch = async path => {
      const p = decodeURIComponent(String(path));
      if (p.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: {} });
      if (p.endsWith('candidate/email/settings')) return Response.json({ enabled: true, sendEmail: true });
      if (p.endsWith('emailSimple')) { sent = true; return ok(); }
      if (!sent) return Response.json({ records: p.includes('FROM Task') ? [{ Id: 'old', Subject: 'Old', IsClosed: true }] : [] });
      await held;
      if (!p.includes('FROM Task')) return outcome === 'succeeds' ? Response.json({ records: [] }) : Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 503 });
      return outcome === 'succeeds' ? Response.json({ records: [{ Id: 'old', Subject: 'Old', IsClosed: true }, { Id: 'new', Subject: 'Email: Hi', IsClosed: true }] })
        : Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 503 });
    };
    t.after(() => { session.endSession(); globalThis.fetch = saved; });
    await session.bootstrap();
    const { createMemoryHistory, createRouter } = await import('vue-router');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)', component: { render: () => null } }] });
    const { root, focused } = await mountSfc('/src/records/ActivityLists.vue', { object: 'Contact', id, email: 'ada@example.com' }, t, server, app => app.use(router));
    await settle(); await Vue.nextTick();
    const rows = () => root.find('tr').filter(tr => tr.find('td').length).length;
    const inline = () => root.findAll(el => String(el.props.class ?? '').includes('p-loading-inline')).length;
    assert.equal(rows(), 1);
    const email = root.find('button').find(b => b.text === 'activity.email')!;
    email.focus(); await email.props.onClick(); await Vue.nextTick();
    const dialog = root.find('dialog')[0]!;
    await dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await settle(); await Vue.nextTick();
    assert.equal(dialog.open, false);
    assert.equal(focused(), email, 'focus returns to the Email button');
    assert.equal(rows(), 1, 'the rows stay while refreshing');
    assert.ok(inline() > 0, 'an inline spinner shows');
    assert.equal(root.findAll(el => el.props.role === 'alert').length, 0);
    release(); await settle(); await settle(); await Vue.nextTick();
    assert.equal(inline(), 0);
    if (outcome === 'succeeds') {
      assert.equal(rows(), 2);
      assert.equal(root.findAll(el => el.props.role === 'alert').length, 0);
    } else {
      assert.equal(rows(), 0, 'a failed refresh replaces the rows');
      assert.equal(root.findAll(el => el.props.role === 'alert').length, 1);
    }
  });
}
