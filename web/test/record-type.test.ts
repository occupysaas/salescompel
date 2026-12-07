import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import * as Vue from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';
import { compile } from '@vue/compiler-dom';
import { createServer } from 'vite';

import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import { createMemoryHistory, createRouter } from 'vue-router';
import { renderToString } from 'vue/server-renderer';

const type = (id: string, flags = {}) => ({
  recordTypeId: id, name: 'Type ' + id, master: false, available: true, active: true,
  defaultRecordTypeMapping: false, developerName: id, urls: { layout: '/' + id }, ...flags,
});
const master = type('master', { master: true, defaultRecordTypeMapping: true });
const hidden = type('hidden', { available: false });
for (const count of [0, 1, 2]) {
  test(`New with ${count} available non-master types sends the chosen create payload`, async t => {
    const infos = [master, hidden, ...[type('a'), type('b')].slice(0, count)];
    const writes: unknown[] = [];
    t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
      if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
      if (url.endsWith('/describe')) return Response.json({ fields: [{ name: 'RecordTypeId', createable: true, type: 'reference' }], recordTypeInfos: infos });
      if (url.endsWith('/layouts')) return Response.json({ layouts: [] });
      if (init.method === 'POST' && url.endsWith('/Account')) {
        writes.push(JSON.parse(String(init.body))); return Response.json({ id: 'new' });
      }
      return Response.json({ records: [] });
    });
    await bootstrap(); t.after(signOut);
    const state = new FormState();
    await state.open('Account');
    assert.equal(state.needsRecordType, count > 1);
    if (count > 1) {
      assert.equal(await state.save(), null);
      state.recordTypeId = 'b';
    }
    assert.equal(await state.save(), 'new');
    assert.deepEqual(writes, [count ? { RecordTypeId: count === 1 ? 'a' : 'b' } : {}]);
  });
}
test('picker labels its options, focuses the default, and only dismisses through its controls', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const path = '/src/records/RecordTypePicker.vue';
  const { default: Picker } = await server.ssrLoadModule(path);
  // Exercise the actual client template and event handlers with native dialog methods as test doubles.
  const { descriptor } = parse(await readFile(new URL('..' + path, import.meta.url), 'utf8'));
  const { bindings } = compileScript(descriptor, { id: 'sync' });
  const { code } = compile(descriptor.template!.content, { mode: 'function', prefixIdentifiers: true, bindingMetadata: bindings });
  const render = new Function('Vue', code)(Vue);
  let focused: Element | undefined;
  class Element {
    tag: string;
    text = ''; open = false;
    props: Record<string, any> = {};
    children: Element[] = [];
    parent: Element | null = null;
    constructor(tag: string) { this.tag = tag; }
    querySelector(selector: string) {
      return selector === 'input:checked' ? this.find('input').find(el => el.props.checked) : undefined;
    }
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
  for (const useDefault of [false, true]) {
    for (const action of ['escape', 'close', 'cancel', 'next']) {
      const root = new Element('root'), cancel = t.mock.fn(), choose = t.mock.fn();
      const options = [type('a'), type('b', { defaultRecordTypeMapping: useDefault })];
      const app = renderer.createApp({ ...Picker, render }, { options, onCancel: cancel, onChoose: choose });
      app.provide(Symbol.for('v-scx'), {}); app.mount(root);
      try {
        const [dialog] = root.find('dialog'), [title] = root.find('h2');
        assert.ok(dialog?.open); assert.equal(title!.text, 'recordType.choose');
        assert.equal(dialog.props['aria-labelledby'], title!.props.id);
        assert.equal(dialog.props.onClick, undefined);
        assert.ok(root.find('fieldset')[0]!.find('legend')[0]!.text);
        const radios = root.find('input'), labels = root.find('label');
        assert.deepEqual(radios.map(r => r.props.type), ['radio', 'radio']);
        assert.ok(radios[0]!.props.name); assert.equal(radios[0]!.props.name, radios[1]!.props.name);
        assert.deepEqual(labels.map(l => l.props.for), radios.map(r => r.props.id));
        assert.equal(focused, radios[Number(useDefault)]); assert.ok(focused!.props.checked);
        const [x] = root.find('header')[0]!.find('button');
        const [back, next] = root.find('footer')[0]!.find('button');
        assert.equal(x!.props['aria-label'], 'action.close');
        assert.equal(back!.text, 'action.cancel'); assert.equal(next!.text, 'recordType.next');
        if (action === 'escape') dialog.props.onCancel({ preventDefault() {} });
        else if (action === 'next') {
          radios[Number(!useDefault)]!.props.onChange(); await Vue.nextTick();
          next!.props.onClick();
        } else (action === 'close' ? x : back)!.props.onClick();
        assert.equal(cancel.mock.callCount(), Number(action !== 'next'));
        assert.deepEqual(choose.mock.calls.map(c => c.arguments), action === 'next' ? [[useDefault ? 'a' : 'b']] : []);
      } finally { app.unmount(); }
    }
  }
});
test('record view resolves a described type even when unavailable for new records', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { default: View } = await server.ssrLoadModule('/src/records/RecordView.vue');
  const state = { record: { RecordTypeId: 'hidden' }, description: { fields: [{ name: 'RecordTypeId' }], recordTypeInfos: [hidden] }, sections: [], related: [], stored: [] };
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: {} }] });
  await router.push('/');
  const render = () => renderToString(Vue.createSSRApp(View, { state }).use(router));
  assert.match(await render(), /Type hidden/);
  state.description.fields = [];
  assert.doesNotMatch(await render(), /Type hidden/);
});
test('all five catalogs translate the record type dialog and field', async () => {
  for (const locale of ['en_US', 'de', 'fr', 'iw', 'pt_BR']) {
    const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${locale}.json`, import.meta.url), 'utf8'));
    for (const key of ['recordType.choose', 'recordType.label', 'recordType.next', 'action.close', 'action.cancel']) assert.ok(messages[key], locale + ' ' + key);
  }
});
