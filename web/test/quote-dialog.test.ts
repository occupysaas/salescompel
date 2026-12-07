import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import * as Vue from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';
import { compile } from '@vue/compiler-dom';
import { createServer } from 'vite';

test('Start Sync modal keeps focus, dismissal, retry and a single pending PATCH together', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const path = '/src/records/QuoteSync.vue';
  const { default: Sync } = await server.ssrLoadModule(path);
  // Exercise the actual client template and event handlers with native dialog methods as test doubles.
  const { descriptor } = parse(await readFile(new URL('..' + path, import.meta.url), 'utf8'));
  const { bindings } = compileScript(descriptor, { id: 'sync' });
  const { code } = compile(descriptor.template!.content, { mode: 'function', prefixIdentifiers: true, bindingMetadata: bindings });
  const render = new Function('Vue', code)(Vue);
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
  let focused: Element | undefined;
  class Element {
    tag: string;
    text = ''; open = false;
    props: Record<string, any> = {};
    children: Element[] = [];
    parent: Element | null = null;
    constructor(tag: string) { this.tag = tag; }
    focus() { focused = this; }
    showModal() { this.open = true; }
    close() { this.open = false; }
    find(tag: string): Element[] {
      return this.children.flatMap(el => [...(el.tag === tag ? [el] : []), ...el.find(tag)]);
    }
  }
  const renderer = Vue.createRenderer<Element, Element>({
    createElement: tag => Vue.markRaw(new Element(tag)), createText: () => new Element('#text'), createComment: () => new Element('#comment'),
    setText(el, text) { el.text = text; }, setElementText(el, text) { el.text = text; },
    patchProp(el, key, _, value) { el.props[key] = value; },
    insert(el, parent, before) { el.parent = parent; parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el); },
    remove(el) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); },
    parentNode: el => el.parent, nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] ?? null,
  });
  const root = new Element('root'), saved = t.mock.fn();
  const syncing = Vue.ref(false);
  const component = { ...Sync, render };
  const app = renderer.createApp(() => Vue.h(component, { opportunity: 'opp', quote: 'quote', loading: false, syncing: syncing.value, onSaved: saved }));
  app.provide(Symbol.for('v-scx'), {}); app.mount(root); t.after(() => app.unmount());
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
    await trigger.props.onClick(); await Vue.nextTick();
    assert.equal(dialog!.open, true); assert.equal(focused, cancel);
  }
  for (const dismiss of [() => dialog.props.onCancel({ preventDefault() {} }), () => x!.props.onClick(), () => cancel!.props.onClick()]) {
    await open();
    await dismiss(); await Vue.nextTick();
    assert.equal(dialog.open, false); assert.equal(focused, trigger);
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
  assert.ok(dialog.find('p').some(p => p.props.role === 'alert' && p.text === 'quote.syncFailed'));
  const retry = start!.props.onClick();
  await new Promise(resolve => setImmediate(resolve));
  complete(new Response(null, { status: 204 }));
  await retry; await Vue.nextTick();
  assert.equal(dialog.open, false); assert.equal(saved.mock.callCount(), 1);
  assert.equal(patches.length, 2);
  syncing.value = true;
  await Vue.nextTick();
  const stop = trigger.props.onClick();
  await new Promise(resolve => setImmediate(resolve));
  complete(Response.json([{ errorCode: 'INVALID_FIELD' }], { status: 400 }));
  await stop; await Vue.nextTick();
  assert.ok(root.find('p').some(p => p.props.role === 'alert' && p.text === 'quote.stopFailed'));
});
