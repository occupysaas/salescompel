import { test, before, after, afterEach, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { readFile, readdir } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h, computed, nextTick } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { RecordState } from '../src/records/record-state.ts';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';
// Plan 63: a live roll-up is a read-only calculated field; while it is being calculated its value carries a note.
Object.defineProperty(globalThis, 'location', { configurable: true, value: new URL('https://app.example.test') });
const originalFetch = globalThis.fetch;
const id = '001000000000001AAA';
const catalogDir = new URL('../../locales/messages/', import.meta.url);
const catalog = async (code: string) => JSON.parse(await readFile(new URL(`${code}.json`, catalogDir), 'utf8')) as Record<string, string>;
const rollup = (name: string, label: string) => ({ name, label, type: 'double', precision: 18, scale: 0, nillable: true, calculated: true, updateable: false, createable: false });
const description = { name: 'Thing__c', label: 'Thing', updateable: true, deletable: true, createable: true, fields: [{ name: 'Name', label: 'Name', type: 'string', length: 80, nameField: true, nillable: false, updateable: true, createable: true }, rollup('Children__c', 'Children'), rollup('Total__c', 'Total'), rollup('Failed__c', 'Failed')] };
const layout = { layouts: [{ detailLayoutSections: [{ heading: 'Main', columns: 1, layoutRows: [{ layoutItems: [{ layoutComponents: ['Name', 'Children__c', 'Total__c', 'Failed__c'].map(value => ({ type: 'Field', value })) }] }] }] }] };
const rollups = { rollups: [{ name: 'Children__c', label: 'Children', operation: 'count', status: 'calculating' }, { name: 'Total__c', label: 'Total', operation: 'sum', status: 'ready' }, { name: 'Failed__c', label: 'Failed', operation: 'max', status: 'failed' }] };
const reset = async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); };
afterEach(async () => { await reset(); globalThis.fetch = originalFetch; });
async function setup(answer: () => Response | Promise<Response>, onWrite?: (method: string, body: string) => void) {
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u', locale: 'en_US' } });
    if (init?.method === 'PATCH' || init?.method === 'POST') { onWrite?.(init.method, String(init.body)); return init.method === 'POST' ? Response.json({ id }) : new Response(null, { status: 204 }); }
    if (url.endsWith('/rollups')) return answer();
    if (url.endsWith('/describe/layouts')) return Response.json(layout);
    if (url.endsWith('/describe')) return Response.json(description);
    if (url.endsWith('/storedFields')) return Response.json({ storedFields: [] });
    if (url.includes('FROM Organization')) return Response.json({ records: [{ DefaultCurrencyIsoCode: 'EUR' }] });
    if (url.includes('/query')) return Response.json({ records: [] });
    return Response.json({ Id: id, Name: 'Parent', Children__c: 2, Total__c: 30, Failed__c: null });
  };
  await bootstrap();
}
let server: Awaited<ReturnType<typeof createServer>>;
let View: unknown; let i18n: any;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p63-t16-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, hmr: { port: 24863 } }, appType: 'custom' });
  View = (await server.ssrLoadModule('/src/records/RecordView.vue')).default;
  i18n = (await server.ssrLoadModule('/src/i18n.ts')).i18n;
  i18n.global.setLocaleMessage('en_US', await catalog('en_US'));
});
after(async () => { await server?.close(); });
async function render(state: object, locale = 'en_US') {
  if (locale !== 'en_US') i18n.global.setLocaleMessage(locale, await catalog(locale));
  i18n.global.locale.value = locale;
  try {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const app = createSSRApp({ render: () => h(View as never, { state }) }); app.use(router).use(i18n);
    return await renderToString(app);
  } finally { i18n.global.locale.value = 'en_US'; }
}
// The value cell of the field with this label.
function cell(html: string, label: string): string {
  const found = new RegExp(`<dt[^>]*><bdi[^>]*>${label}</bdi></dt><dd[^>]*>([\\s\\S]*?)</dd>`).exec(html)?.[1];
  assert.ok(found !== undefined, `no value cell for ${label}`); return found;
}
async function opened(answer: () => Response | Promise<Response>) {
  await setup(answer); const state = new RecordState(); await state.open('Thing__c', id); return state;
}

test('a calculating roll-up shows the note next to its value; ready and failed ones show none', async () => {
  const state = await opened(() => Response.json(rollups));
  assert.deepEqual(state.calculating, ['Children__c']);
  const html = await render(state);
  assert.match(cell(html, 'Children'), /2[\s\S]*<span class="calculating"[^>]*> ?Calculating<\/span>/);
  assert.doesNotMatch(cell(html, 'Total'), /Calculating|class="calculating"/); assert.match(cell(html, 'Total'), /30/);
  assert.doesNotMatch(cell(html, 'Failed'), /Calculating|class="calculating"/);
});

test('a failed or missing roll-ups endpoint never blocks or fails the record page', async () => {
  const answers: [string, () => Response | Promise<Response>][] = [
    ['500', () => Response.json([{ errorCode: 'UNKNOWN_EXCEPTION', message: 'private' }], { status: 500 })],
    ['404', () => Response.json([{ errorCode: 'NOT_FOUND', message: 'private' }], { status: 404 })],
    ['network', () => Promise.reject(new TypeError('network down'))],
    ['failed only', () => Response.json({ rollups: [{ name: 'Failed__c', label: 'Failed', operation: 'max', status: 'failed' }] })],
  ];
  for (const [name, answer] of answers) {
    const state = await opened(answer);
    assert.equal(state.record.Name, 'Parent', name); assert.equal(state.description?.name, 'Thing__c', name);
    assert.equal(state.error, '', name); assert.equal(state.notFound, false, name); assert.equal(state.loading, false, name);
    assert.deepEqual(state.calculating, [], name);
    const html = await render(state);
    assert.match(cell(html, 'Children'), /2/, name); assert.doesNotMatch(html, /class="calculating"/, name);
    await reset();
  }
  // A refresh whose roll-ups request fails drops the earlier note rather than keeping it.
  let fail = false;
  const state = await opened(() => fail ? new Response(null, { status: 500 }) : Response.json(rollups));
  assert.deepEqual(state.calculating, ['Children__c']);
  fail = true; await state.refresh();
  assert.deepEqual(state.calculating, []); assert.equal(state.error, ''); assert.equal(state.record.Name, 'Parent');
});

test('a calculated roll-up is never listed in the "Stored, not enforced" panel', async () => {
  const state = await opened(() => Response.json(rollups));
  let html = await render(state);
  assert.doesNotMatch(html, /Stored, not enforced/); assert.match(cell(html, 'Children'), /2/);
  state.stored = [{ name: 'Formula__c', label: 'Formula', type: 'formula' }];
  html = await render(state);
  const panel = /<section[^>]*role="note"[^>]*>([\s\S]*?)<\/section>/.exec(html)?.[1] ?? '';
  assert.match(panel, /Stored, not enforced/); assert.match(panel, /Formula__c/);
  assert.doesNotMatch(panel, /Children__c|Total__c|Failed__c/);
});

test('the edit form keeps a roll-up read-only and never sends it', async () => {
  const bodies: string[] = [];
  await setup(() => Response.json(rollups), (_method, body) => { bodies.push(body); });
  const state = new FormState(); await state.open('Thing__c', id);
  const field = state.fields.find(f => f.name === 'Children__c');
  assert.ok(field); assert.equal(state.writable(field), false);
  state.values.Name = 'Changed'; state.values.Children__c = '99';
  assert.equal(await state.save(), id); assert.deepEqual(JSON.parse(bodies.at(-1)!), { Name: 'Changed' });
  await state.open('Thing__c');
  assert.equal(state.writable(state.fields.find(f => f.name === 'Children__c')!), false);
  state.values.Name = 'New'; state.values.Children__c = '5';
  assert.equal(await state.save(), id); assert.equal('Children__c' in JSON.parse(bodies.at(-1)!), false);
});

test('the note text comes from each locale catalog', async () => {
  const files = (await readdir(catalogDir)).filter(f => f.endsWith('.json'));
  assert.ok(files.length >= 5);
  const state = await opened(() => Response.json(rollups));
  for (const file of files) {
    const code = file.slice(0, -'.json'.length);
    const text = (await catalog(code))['field.calculating'];
    assert.equal(typeof text, 'string', code); assert.ok(text!.trim(), code);
    assert.ok((await catalog(code))['error.UNABLE_TO_LOCK_ROW']?.trim(), code);
    assert.match(cell(await render(state, code), 'Children'), /<span class="calculating"[^>]*>/, code);
    assert.ok(cell(await render(state, code), 'Children').includes(`${text}</span>`), code);
  }
  assert.match(cell(await render(state, 'de'), 'Children'), /Wird berechnet/);
  assert.doesNotMatch(cell(await render(state, 'de'), 'Children'), /Calculating/);
});

// RecordForm as a route modal over a list, as in form.test.ts, with the English catalog loaded.
async function mountEdit(t: TestContext) {
  const sfc = await startServer(t);
  globalThis.fetch = (async (path: string, init?: RequestInit) => {
    const url = String(path);
    if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'PATCH') return Response.json([{ errorCode: 'UNABLE_TO_LOCK_ROW', message: 'private' }], { status: 409 });
    if (url.endsWith('/describe/layouts')) return Response.json(layout);
    if (url.endsWith('/describe')) return Response.json(description);
    if (url.endsWith(`/${id}`)) return Response.json({ Id: id, Name: 'Parent', Children__c: 2 });
    return Response.json({ records: [] });
  }) as typeof fetch;
  const session = await sfc.ssrLoadModule('/src/session.ts');
  await session.bootstrap();
  t.after(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await session.signOut(); });
  (await sfc.ssrLoadModule('/src/i18n.ts')).i18n.global.setLocaleMessage('en_US', await catalog('en_US'));
  const { installRouteModals } = await sfc.ssrLoadModule('/src/app/route-modal.ts');
  const { appRoutes } = await sfc.ssrLoadModule('/src/app/routes.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as unknown, replaceState(state: unknown) { this.state = state; } } });
  await router.push('/o/Thing__c'); await router.push(`/r/Thing__c/${id}/edit`);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  const record = router.currentRoute.value.matched.at(-1)!;
  const mounted = await mountSfc('/src/records/RecordForm.vue', { object: 'Thing__c', id }, t, sfc, app => { app.use(router); app.provide(matchedRouteKey, computed(() => record)); });
  t.after(() => { delete (globalThis as any).window; });
  for (let i = 0; i < 200 && !mounted.root.find('form').length; i++) await new Promise(r => setImmediate(r));
  const modal = mounted.root.find('dialog')[0] as FakeElement;
  return { modal, form: mounted.root.find('form')[0]! };
}

test('a save answered 409 UNABLE_TO_LOCK_ROW shows the catalog sentence, not the raw code', async t => {
  const { modal, form } = await mountEdit(t);
  const input = form.find('input')[0]!; (input as any).value = 'Changed'; input.dispatch('input'); await nextTick();
  await form.props.onSubmit({ preventDefault() {} });
  for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r));
  const alert = modal.find('p').find(p => p.props.role === 'alert');
  assert.ok(alert);
  const [message, code] = alert.find('bdi');
  assert.equal(message!.text, 'The record changed at the same time. Please try again.');
  assert.equal(code, undefined);
  assert.doesNotMatch(alert.findAll(() => true).map(e => e.text).join(' '), /UNABLE_TO_LOCK_ROW/);
});
