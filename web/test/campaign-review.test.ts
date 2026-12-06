import test from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
import { createRenderer, createSSRApp, h, markRaw } from 'vue';
import { renderToString } from 'vue/server-renderer';

test('campaign dialog restores focus, wraps Tab, and blocks dismissal during save', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { default: Dialog } = await server.ssrLoadModule('/src/records/AddToCampaign.vue');
  const { bootstrap } = await server.ssrLoadModule('/src/session.ts');
  let finishSave: () => void;
  t.mock.method(globalThis, 'fetch', async (path: string) => {
    if (path.includes('/query?')) return Response.json({ records: [] });
    if (path.endsWith('/CampaignMember')) {
      await new Promise<void>(resolve => { finishSave = resolve; });
      return Response.json({ id: 'member' });
    }
    return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
  });
  await bootstrap();
  const document = { activeElement: null as unknown };
  Object.defineProperty(globalThis, 'document', { configurable: true, value: document });
  t.after(() => Reflect.deleteProperty(globalThis, 'document'));
  const control = () => markRaw({ focus() { document.activeElement = this; } });
  const opener = control(), input = control(), cancel = control();
  const close = t.mock.fn();
  // Mount the component lifecycle with stand-ins for the native dialog and focusable controls.
  const renderer = createRenderer({ createComment: () => ({}), insert() {}, remove() {}, nextSibling() { return null; } } as any);
  const app = renderer.createApp({ ...Dialog, render: () => null }, { object: 'Lead', id: 'lead' });
  app.provide(Symbol.for("v-scx"), {});
  const vm = app.mount({}).$.setupState;
  vm.dialog = { showModal() {}, close, querySelectorAll: () => [input, cancel] };
  vm.campaignInput = input;
  opener.focus();
  await vm.open();
  assert.equal(document.activeElement, input);
  const preventDefault = t.mock.fn();
  vm.trap({ key: 'Tab', shiftKey: true, preventDefault });
  assert.equal(document.activeElement, cancel);
  vm.trap({ key: 'Tab', shiftKey: false, preventDefault });
  assert.equal(document.activeElement, input);
  assert.equal(preventDefault.mock.callCount(), 2);
  vm.close();
  assert.equal(document.activeElement, opener);
  await vm.open();
  vm.status = 'Sent';
  const saving = vm.save();
  vm.close();
  assert.equal(close.mock.callCount(), 1);
  await new Promise(resolve => setImmediate(resolve));
  finishSave!();
  await saving;
  assert.equal(document.activeElement, opener);
  assert.equal(close.mock.callCount(), 2);
  await vm.open();
  app.unmount();
  assert.equal(close.mock.callCount(), 3);
});

test('campaign status picker renders an unlisted current value', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { default: Field } = await server.ssrLoadModule('/src/records/FieldInput.vue');
  const html = await renderToString(createSSRApp({ render: () => h(Field, {
    statusCampaign: '', field: { name: 'Status', type: 'picklist' }, label: 'Status',
    modelValue: 'Archived', creating: false, readonly: false, display: '', disabled: false,
    currency: 'USD', locale: 'en_US', lookupOptions: [],
  }) }));
  assert.match(html, /<option[^>]*value="Archived"[^>]*selected[^>]*>Archived<\/option>/);
});

test('campaign errors use the localized prefix except for the duplicate message', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', { 'state.error': 'Error:', 'campaign.accessDenied': 'You need edit access to this campaign.' });
  async function renderAlert(name: string, props: object, state: object) {
    const { default: component } = await server.ssrLoadModule('/src/records/' + name + '.vue');
    const app = createSSRApp({ ...component, serverPrefetch() { Object.assign(this.$.setupState, state); } }, props);
    const html = await renderToString(app);
    return html.match(/<p\b[^>]*role="alert"[^>]*>.*?<\/p>/s)?.[0] ?? '';
  }
  for (const key of ['error', 'lookupError']) {
    const alert = await renderAlert('AddToCampaign', { object: 'Contact', id: 'contact' }, { [key]: 'REQUEST_FAILED' });
    assert.match(alert, /Error:.*REQUEST_FAILED/s);
  }
  const denied = await renderAlert("AddToCampaign", { object: "Contact", id: "contact" }, { error: "INSUFFICIENT_ACCESS_OR_READONLY" });
  assert.match(denied, /You need edit access to this campaign/);
  const duplicate = await renderAlert('AddToCampaign', { object: 'Lead', id: 'lead' }, { error: 'Already a campaign member.' });
  assert.match(duplicate, /Already a campaign member\./);
  assert.doesNotMatch(duplicate, /Error:/);
  const fieldAlert = await renderAlert('FieldInput', {
    field: { name: 'Status', type: 'picklist' }, label: 'Status', modelValue: '', disabled: false,
    readonly: false, display: '', locale: 'en_US', currency: 'USD', lookupOptions: [], creating: false,
  }, { statusError: 'REQUEST_FAILED' });
  assert.match(fieldAlert, /class="p-error"/);
});

test('campaign dialog fields have exact accessible names', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { default: Dialog } = await server.ssrLoadModule('/src/records/AddToCampaign.vue');
  const html = await renderToString(createSSRApp(Dialog, { object: 'Lead', id: 'lead' }));
  // A label wrapping a select adds the selected option to its name, so labels point at controls by id.
  for (const control of ['input', 'select']) {
    const id = new RegExp(`<${control}[^>]* id="([^"]+)"`).exec(html)?.[1];
    assert.ok(id, control);
    assert.match(html, new RegExp(`<label for="${id}"[^>]*>[^<]+</label>`));
  }
  assert.doesNotMatch(html, /<label[^>]*>[^<]*<(input|select)/);
});
