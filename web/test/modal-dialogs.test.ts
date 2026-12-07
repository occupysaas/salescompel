import test from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

// `ref` is passed as a prop so the test can call the component's exposed open().
async function mount(t: Parameters<typeof mountSfc>[2], path: string, props: Record<string, unknown>) {
  const server = await startServer(t);
  const exposed = Vue.ref<{ open(): unknown }>();
  const mounted = await mountSfc(path, { ref: exposed, ...props }, t, server);
  const dialog = mounted.root.find('dialog')[0] as FakeElement;
  const x = dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  const button = (match: (b: FakeElement) => boolean) => dialog.find('button').find(match)!;
  return { ...mounted, exposed, dialog, x, button };
}
type Mounted = Awaited<ReturnType<typeof mount>>;
function expectModal(m: Mounted, safe: FakeElement) {
  assert.ok(m.dialog.find('h2').some(h => h.props['data-modal-title'] !== undefined), 'title carries data-modal-title');
  assert.ok(m.x, 'X named Close');
  assert.equal(m.dialog.open, true);
  assert.equal(m.focused(), safe);
}
const initial = (b: FakeElement) => b.props['data-initial'] !== undefined;
const danger = (b: FakeElement) => String(b.props.class).includes('p-danger');

test('DeleteDialog: shared modal with focus on Cancel and a danger Confirm', async t => {
  const m = await mount(t, '/src/records/DeleteDialog.vue', { busy: false });
  await m.exposed.value!.open();
  expectModal(m, m.button(initial));
  const [, cancel, confirm] = m.dialog.find('button');
  assert.equal(cancel!.text, 'action.cancel');
  assert.ok(danger(confirm!));
});

test('DeleteDialog: busy disables the X, Cancel and Confirm', async t => {
  const m = await mount(t, '/src/records/DeleteDialog.vue', { busy: true });
  assert.equal(m.x.props.disabled, true);
  assert.equal(m.button(danger).props.disabled, true);
  assert.equal(m.button(initial).props.disabled, true, 'Cancel');
});

test('CloseStageDialog: shared modal with focus on Cancel; close() reports whether it was open', async t => {
  const stages = [{ ApiName: 'Won', MasterLabel: 'Won', IsClosed: true, IsWon: true, SortOrder: 1 }];
  const m = await mount(t, '/src/records/CloseStageDialog.vue', { stages, busy: false });
  assert.equal((m.exposed.value as any).close(), false);
  m.element('button').focus();
  await m.exposed.value!.open(); await Vue.nextTick();
  expectModal(m, m.button(initial));
  assert.equal((m.exposed.value as any).close(), true);
  assert.equal(m.dialog.open, false);
});

test('CloseStageDialog: busy disables the X and Cancel, and Escape does not close', async t => {
  const stages = [{ ApiName: 'Won', MasterLabel: 'Won', IsClosed: true, IsWon: true, SortOrder: 1 }];
  const m = await mount(t, '/src/records/CloseStageDialog.vue', { stages, busy: true });
  await m.exposed.value!.open(); await Vue.nextTick();
  assert.equal(m.x.props.disabled, true);
  assert.equal(m.button(initial).props.disabled, true, 'Cancel');
  await m.dialog.props.onCancel({ preventDefault() {} }); await Vue.nextTick();
  assert.equal(m.dialog.open, true);
});

test('AddToCampaign: shared modal with focus on the campaign field', async t => {
  const server = await startServer(t);
  const { bootstrap, signOut } = await server.ssrLoadModule('/src/session.ts');
  t.mock.method(globalThis, 'fetch', async (url: string) => url.includes('query')
    ? Response.json({ records: [] }) : Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } }));
  await bootstrap(); t.after(signOut);
  const { root, focused } = await mountSfc('/src/records/AddToCampaign.vue', { object: 'Lead', id: 'l1' }, t, server);
  const dialog = root.find('dialog')[0]!;
  await root.find('button')[0]!.props.onClick(); await Vue.nextTick();
  assert.ok(dialog.find('h2').some(h => h.props['data-modal-title'] !== undefined));
  assert.ok(dialog.find('button').some(b => b.props['aria-label'] === 'action.close'));
  assert.equal(dialog.open, true);
  assert.equal(focused(), dialog.find('input')[0]);
});
