import test, { afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { emailDefaults, loadEmailSettings, sendEmail, emailAllowed } from '../src/records/email-state.ts';
import { ApiError } from '../src/api.ts';
import { bootstrap, signOut } from '../src/session.ts';

const id = '003000000000001AAA';
const original = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; });
type Handler = (path: string, init?: RequestInit) => Response | Promise<Response>;
async function serve(handler: Handler) {
  globalThis.fetch = async (path, init) => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: {} })
    : String(path).endsWith('/session/logout') ? new Response(null, { status: 204 }) : handler(String(path), init);
  await bootstrap();
}
const form = { to: 'ada@example.com, bo@example.com', cc: 'cy@example.com', bcc: '', subject: 'Hi', body: 'Line 1\nLine 2' };

test('Contact and Lead email the person; other objects relate the email', () => {
  for (const object of ['Contact', 'Lead']) {
    assert.deepEqual(emailDefaults(object, { Id: id, Email: 'ada@example.com' }), { to: 'ada@example.com', recipientId: id });
    assert.deepEqual(emailDefaults(object, { Id: id }), { to: '', recipientId: id });
  }
  for (const object of ['Account', 'Opportunity']) {
    assert.deepEqual(emailDefaults(object, { Id: id, Email: 'x@example.com' }), { to: '', relatedRecordId: id });
  }
});

test('sendEmail posts one logged input with the exact body', async () => {
  const calls: { path: string; method?: string; body: unknown }[] = [];
  await serve((path, init) => {
    calls.push({ path, method: init?.method, body: JSON.parse(String(init?.body)) });
    return Response.json([{ actionName: 'emailSimple', errors: null, isSuccess: true, outputValues: null }]);
  });
  await sendEmail({ ...form, recipientId: id });
  await sendEmail({ ...form, relatedRecordId: id });
  assert.deepEqual(calls, [{
    path: '/services/data/v65.0/actions/standard/emailSimple', method: 'POST',
    body: { inputs: [{ emailAddresses: form.to, ccRecipientAddressList: form.cc, bccRecipientAddressList: '', emailSubject: 'Hi',
      emailBody: form.body, logEmailOnSend: true, recipientId: id }] },
  }, {
    path: '/services/data/v65.0/actions/standard/emailSimple', method: 'POST',
    body: { inputs: [{ emailAddresses: form.to, ccRecipientAddressList: form.cc, bccRecipientAddressList: '', emailSubject: 'Hi',
      emailBody: form.body, logEmailOnSend: true, relatedRecordId: id }] },
  }]);
});

test('a refused send surfaces the first error message', async () => {
  const refusal = [{ actionName: 'emailSimple', isSuccess: false,
    errors: [{ statusCode: 'INVALID_EMAIL_ADDRESS', message: 'Invalid email address: nope', fields: [] }] }];
  await serve(() => Response.json(refusal, { status: 400 }));
  await assert.rejects(sendEmail({ ...form, to: 'nope' }), e => e instanceof ApiError && e.status === 400
    && e.code === 'INVALID_EMAIL_ADDRESS' && e.message === 'Invalid email address: nope');
  // A failed result in a 200 answer counts as a failure too.
  await signOut();
  await serve(() => Response.json(refusal));
  await assert.rejects(sendEmail(form), e => e instanceof ApiError && e.message === 'Invalid email address: nope');
});

test('email settings are read once per session and gate the Email action', async () => {
  let reads = 0;
  await serve(path => {
    assert.equal(path, '/services/data/v65.0/candidate/email/settings');
    reads++;
    return Response.json({ enabled: true, sendEmail: false });
  });
  assert.deepEqual(await loadEmailSettings(), { enabled: true, sendEmail: false });
  await loadEmailSettings();
  assert.equal(reads, 1);
  await signOut(); await bootstrap(); await loadEmailSettings();
  assert.equal(reads, 2);
  assert.equal(emailAllowed({ enabled: true, sendEmail: true }), true);
  assert.equal(emailAllowed({ enabled: true, sendEmail: false }), false);
  assert.equal(emailAllowed({ enabled: false, sendEmail: true }), false);
});

for (const [settings, shown] of [[{ enabled: true, sendEmail: true }, true], [{ enabled: false, sendEmail: true }, false],
  [{ enabled: true, sendEmail: false }, false], [null, false]] as const) {
  test(`the Email button is ${shown ? 'shown' : 'hidden'} for ${JSON.stringify(settings)}`, async t => {
    const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
    const server = await startServer(t);
    const session = await server.ssrLoadModule('/src/session.ts');
    const saved = globalThis.fetch;
    globalThis.fetch = async path => String(path).endsWith('/session/token')
      ? Response.json({ accessToken: 'mock', expiresIn: 300, user: {} })
      : String(path).endsWith('candidate/email/settings')
        ? (settings ? Response.json(settings) : new Response(null, { status: 503 }))
        : Response.json({ records: [] });
    t.after(() => { session.endSession(); globalThis.fetch = saved; });
    await session.bootstrap();
    const { createMemoryHistory, createRouter } = await import('vue-router');
    const router = createRouter({ history: createMemoryHistory(), routes: [] });
    const { root } = await mountSfc('/src/records/ActivityLists.vue', { object: 'Contact', id, email: 'ada@example.com' }, t, server, app => app.use(router));
    await new Promise(resolve => setImmediate(resolve));
    const buttons = root.find('button').filter(el => el.text === 'activity.email');
    assert.equal(buttons.length, shown ? 1 : 0);
  });
}
