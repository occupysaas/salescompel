import test from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
import * as Vue from 'vue';
import { createSSRApp, h } from 'vue';
import { mountSfc, startServer } from './support/sfc-renderer.ts';
import { renderToString } from 'vue/server-renderer';

test('campaign dialog restores focus and blocks dismissal during save', async t => {
  const server = await startServer(t);
  const { bootstrap, signOut } = await server.ssrLoadModule('/src/session.ts');
  let finishSave: () => void;
  t.mock.method(globalThis, 'fetch', async (path: string) => {
    if (path.includes('/query?')) return Response.json({ records: [] });
    if (path.endsWith('/CampaignMember')) {
      await new Promise<void>(resolve => { finishSave = resolve; });
      return Response.json({ id: 'member' });
    }
    return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
  });
  await bootstrap(); t.after(signOut);
  const saved = t.mock.fn();
  const { root, focused } = await mountSfc('/src/records/AddToCampaign.vue', { object: 'Lead', id: 'lead', onSaved: saved }, t, server);
  const trigger = root.find('button')[0]!;
  const dialog = root.find('dialog')[0]!;
  const [x, cancel] = dialog.find('button');
  async function open() { trigger.focus(); await trigger.props.onClick(); await Vue.nextTick(); }
  await open();
  assert.equal(focused(), dialog.find('input')[0]);
  await cancel!.props.onClick();
  assert.equal(dialog.open, false);
  assert.equal(focused(), trigger);
  await open();
  dialog.find('select')[0]!.props['onUpdate:modelValue']('Sent');
  await Vue.nextTick();
  const saving = dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} });
  await new Promise(resolve => setImmediate(resolve));
  await dialog.props.onCancel({ preventDefault() {} });
  await x!.props.onClick();
  assert.equal(dialog.open, true);
  assert.equal(x!.props.disabled, true);
  finishSave!();
  await saving; await Vue.nextTick();
  assert.equal(dialog.open, false);
  assert.equal(focused(), trigger);
  assert.equal(saved.mock.callCount(), 1);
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

test('campaign errors show the localized sentence for a code and keep the duplicate message', async t => {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', { 'error.REQUEST_FAILED': 'The request failed.', 'error.unknown': 'Something went wrong.', 'campaign.accessDenied': 'You need edit access to this campaign.' });
  async function renderAlert(name: string, props: object, state: object) {
    const { default: component } = await server.ssrLoadModule('/src/records/' + name + '.vue');
    const app = createSSRApp({ ...component, serverPrefetch() { Object.assign(this.$.setupState, state); } }, props);
    const html = await renderToString(app);
    return html.match(/<p\b[^>]*role="alert"[^>]*>.*?<\/p>/s)?.[0] ?? '';
  }
  for (const key of ['error', 'lookupError']) {
    const alert = await renderAlert('AddToCampaign', { object: 'Contact', id: 'contact' }, { [key]: 'REQUEST_FAILED' });
    assert.match(alert, /The request failed\./);
    assert.doesNotMatch(alert, /REQUEST_FAILED/);
  }
  // A code the catalogs don't know: the generic sentence, then the code.
  const unknown = await renderAlert('AddToCampaign', { object: 'Contact', id: 'contact' }, { error: 'BRAND_NEW_CODE' });
  assert.match(unknown, /Something went wrong\..*<bdi dir="ltr">BRAND_NEW_CODE<\/bdi>/s);
  const denied = await renderAlert("AddToCampaign", { object: "Contact", id: "contact" }, { error: "INSUFFICIENT_ACCESS_OR_READONLY" });
  assert.match(denied, /You need edit access to this campaign/);
  const duplicate = await renderAlert('AddToCampaign', { object: 'Lead', id: 'lead' }, { error: 'Already a campaign member.' });
  assert.match(duplicate, /Already a campaign member\./);
  assert.doesNotMatch(duplicate, /Something went wrong|The request failed/);
  const fieldAlert = await renderAlert('FieldInput', {
    field: { name: 'Status', type: 'picklist' }, label: 'Status', modelValue: '', disabled: false,
    readonly: false, display: '', locale: 'en_US', currency: 'USD', lookupOptions: [], creating: false,
  }, { statusError: 'REQUEST_FAILED' });
  assert.match(fieldAlert, /class="p-error"/);
  assert.match(fieldAlert, /The request failed\./);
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
