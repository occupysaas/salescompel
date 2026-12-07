import test from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { mountSfc, startServer } from './support/sfc-renderer.ts';

test('Start Sync modal keeps focus, dismissal, retry and a single pending PATCH together', async t => {
  const server = await startServer(t);
  const { bootstrap, signOut } = await server.ssrLoadModule('/src/session.ts');
  let complete!: (response: Response) => void;
  const patches: unknown[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (init.method === 'PATCH') {
      assert.ok(url.endsWith('/sobjects/Opportunity/opp'));
      patches.push(JSON.parse(String(init.body)));
      return new Promise<Response>(resolve => { complete = resolve; });
    }
    return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
  });
  await bootstrap(); t.after(signOut);
  const saved = t.mock.fn();
  const props = Vue.reactive({ opportunity: 'opp', quote: 'quote', loading: false, syncing: false, onSaved: saved });
  const { root, focused } = await mountSfc('/src/records/QuoteSync.vue', props, t, server);
  const dialog = root.find('dialog')[0];
  assert.ok(dialog, 'Start Sync confirmation dialog');
  assert.equal(dialog.props.onClick, undefined);
  const trigger = root.find('button')[0]!;
  const [x, cancel, start] = dialog.find('button');
  assert.equal(dialog.props['aria-labelledby'], dialog.find('h2')[0]!.props.id);
  assert.equal(x!.props['aria-label'], 'action.close');
  assert.equal(cancel!.text, 'action.cancel');
  assert.equal(start!.text, 'quote.startSync');
  async function open() {
    trigger.focus(); // a real click focuses the button; the modal returns focus to it
    await trigger.props.onClick(); await Vue.nextTick();
    assert.equal(dialog!.open, true); assert.equal(focused(), cancel);
  }
  for (const dismiss of [() => dialog.props.onCancel({ preventDefault() {} }), () => x!.props.onClick(), () => cancel!.props.onClick()]) {
    await open();
    await dismiss(); await Vue.nextTick();
    assert.equal(dialog.open, false); assert.equal(focused(), trigger);
    assert.equal(patches.length, 0);
  }
  await open();
  const pending = start!.props.onClick();
  start!.props.onClick();
  await new Promise(resolve => setImmediate(resolve));
  for (const button of [x!, cancel!, start!]) assert.equal(button.props.disabled, true);
  dialog.props.onCancel({ preventDefault() {} });
  assert.equal(dialog.open, true);
  assert.deepEqual(patches, [{ SyncedQuoteId: 'quote' }]);
  complete(Response.json([{ errorCode: 'INVALID_FIELD' }], { status: 400 }));
  await pending; await Vue.nextTick();
  assert.equal(dialog.open, true);
  assert.ok(dialog.find('p').some(p => p.props.role === 'alert' && p.find('bdi').some(b => b.text === 'quote.syncFailed')));
  const retry = start!.props.onClick();
  await new Promise(resolve => setImmediate(resolve));
  complete(new Response(null, { status: 204 }));
  await retry; await Vue.nextTick();
  assert.equal(dialog.open, false); assert.equal(saved.mock.callCount(), 1);
  assert.equal(patches.length, 2);
  props.syncing = true;
  await Vue.nextTick();
  const stop = trigger.props.onClick();
  await new Promise(resolve => setImmediate(resolve));
  complete(Response.json([{ errorCode: 'INVALID_FIELD' }], { status: 400 }));
  await stop; await Vue.nextTick();
  assert.ok(root.find('p').some(p => p.props.role === 'alert' && p.text === 'quote.stopFailed'));
});
