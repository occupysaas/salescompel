import test from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { mountSfc, type FakeElement } from './support/sfc-renderer.ts';
import { wrapFocus } from '../src/app/focus-trap.ts';

const AppModal = '/src/app/AppModal.vue';
async function mount(t: Parameters<typeof mountSfc>[2], props: Record<string, unknown> = {}) {
  const close = t.mock.fn();
  const mounted = await mountSfc(AppModal, { title: 'Edit', onClose: close, ...props }, t);
  const [dialog, leave] = mounted.root.find('dialog') as [FakeElement, FakeElement];
  const x = dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  const buttons = (el: FakeElement) => el.find('button');
  return { ...mounted, close, dialog, leave, x, buttons };
}
const esc = () => { const preventDefault = test.mock.fn(); return { preventDefault }; };

test('backdrop click does not close', async t => {
  const { dialog, close } = await mount(t);
  dialog.showModal();
  await dialog.props.onClick?.({ target: dialog });
  assert.equal(dialog.open, true);
  assert.equal(close.mock.callCount(), 0);
});

test('X and Escape close a clean modal', async t => {
  const { dialog, x, close } = await mount(t);
  await x.props.onClick();
  assert.equal(close.mock.callCount(), 1);
  const event = esc();
  await dialog.props.onCancel(event);
  assert.equal(event.preventDefault.mock.callCount(), 1);
  assert.equal(close.mock.callCount(), 2);
});

test('X and Escape ask when dirty', async t => {
  const { dialog, leave, x, close, focused, buttons } = await mount(t, { dirty: true });
  const pending = x.props.onClick();
  await Vue.nextTick();
  assert.equal(leave.open, true);
  assert.equal(close.mock.callCount(), 0);
  const [, keep, discard] = buttons(leave);
  assert.equal(focused(), keep);
  await keep!.props.onClick(); await pending;
  assert.equal(leave.open, false);
  assert.equal(close.mock.callCount(), 0);
  assert.equal(focused(), x);
  const again = dialog.props.onCancel(esc());
  await Vue.nextTick();
  assert.equal(leave.open, true);
  await discard!.props.onClick(); await again;
  assert.equal(close.mock.callCount(), 1);
});

test('busy disables the X', async t => {
  const { dialog, x, close } = await mount(t, { busy: true });
  assert.equal(x.props.disabled, true);
  await dialog.props.onCancel(esc());
  assert.equal(close.mock.callCount(), 0);
});

test('focus returns to the opener, or to the page heading when the opener is gone', async t => {
  const modal = Vue.ref<{ open(): void; close(): void }>();
  const { focused, element } = await mount(t, { ref: modal });
  const opener = element('button'), h1 = element('h1');
  (globalThis as any).document.querySelector = (selector: string) => selector === 'main h1' ? h1 : null;
  opener.focus(); modal.value!.open(); modal.value!.close();
  assert.equal(focused(), opener);
  opener.focus(); modal.value!.open(); opener.isConnected = false; modal.value!.close();
  assert.equal(focused(), h1);
});

test('unmounting while the leave confirmation is open resolves it false', async t => {
  const leave = Vue.ref<{ ask(): Promise<boolean> }>();
  const { app } = await mountSfc('/src/records/LeaveDialog.vue', { ref: leave }, t);
  const pending = leave.value!.ask();
  app.unmount();
  assert.equal(await pending, false);
});

test('wrapFocus wraps both ways', () => {
  const [a, b, c] = [{ id: 'a' }, { id: 'b' }, { id: 'c' }] as unknown as HTMLElement[];
  assert.equal(wrapFocus([a!, b!, c!], c!, false), a);
  assert.equal(wrapFocus([a!, b!, c!], a!, true), c);
  assert.equal(wrapFocus([a!, b!, c!], b!, false), null);
});
