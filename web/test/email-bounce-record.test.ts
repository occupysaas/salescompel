// The record view after the email dialog confirmed a bounced address (Plan 80, D80-12): it shows the bounce fields
// cleared, and the dialog that is still open stays mounted and open.
import assert from 'node:assert/strict';
import test from 'node:test';
import { computed, nextTick, reactive } from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const id = '003000000000001AAA';
const settle = async () => { for (let i = 0; i < 6; i++) await new Promise(done => setImmediate(done)); await nextTick(); };
const text = (el: FakeElement): string => el.text + el.children.map(text).join('');

test('a confirmed address shows the bounce fields cleared without reloading away the open email dialog', async t => {
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const patches: string[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
    if (String(url).endsWith('/session/token')) return Response.json({ accessToken: 'test', expiresIn: 3600, user: {} });
    if (String(url).endsWith('/session/logout')) return new Response(null, { status: 204 });
    const path = decodeURIComponent(String(url).replace('/services/data/v65.0/', ''));
    if (path === 'candidate/email/settings') return Response.json({ enabled: true, sendEmail: true });
    if (init?.method === 'PATCH') { patches.push(path); return new Response(null, { status: 204 }); }
    return Response.json({ records: [], flows: [], runs: [] });
  });
  await session.bootstrap(); t.after(session.signOut);
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const modals = await server.ssrLoadModule('/src/app/route-modal.ts');
  modals.installRouteModals(router, { history: { state: {}, replaceState(state: object) { this.state = state; } } });
  await router.push(`/r/Contact/${id}`);
  const { RecordState } = await server.ssrLoadModule('/src/records/record-state.ts');
  const state = reactive(Object.assign(new RecordState(), { object: 'Contact', id,
    record: { Id: id, Email: 'ada@example.com', EmailBouncedDate: '2026-12-01T10:00:00.000Z', EmailBouncedReason: '550 5.1.1' },
    description: { name: 'Contact', updateable: false, deletable: false, fields: [{ name: 'Email', type: 'email', updateable: true },
      { name: 'EmailBouncedDate', type: 'datetime', updateable: true }, { name: 'EmailBouncedReason', type: 'string', updateable: true }] } }));
  const { root } = await mountSfc('/src/records/RecordView.vue', { state }, t, server, app => {
    app.use(router); app.provide(matchedRouteKey, computed(() => router.currentRoute.value.matched.at(-1)!));
  });
  await settle();
  const reloadKey = state.reloadKey;
  const email = root.find('button').find(b => text(b) === 'activity.email');
  assert.ok(email, 'the email action shows');
  email.props.onClick(); await settle();
  const dialog = root.find('dialog').find(d => d.findAll(el => el.props['data-initial'] !== undefined).length > 0)!;
  assert.equal(dialog.open, true);
  await dialog.find('button').find(b => text(b) === 'email.bounce.confirm')!.props.onClick(); await settle();
  assert.deepEqual(patches, [`sobjects/Contact/${id}`]);
  assert.equal(state.record.EmailBouncedDate, null);
  assert.equal(state.record.EmailBouncedReason, null);
  assert.equal(state.record.Email, 'ada@example.com', 'the rest of the record stays');
  assert.equal(state.reloadKey, reloadKey, 'no reload remounts the activity lists');
  assert.ok(root.find('dialog').includes(dialog), 'the email dialog is still mounted');
  assert.equal(dialog.open, true, 'and still open');
});
