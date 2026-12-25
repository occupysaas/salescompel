// Setup → Named Credentials, mounted against a fake request seam (no network): the routes, the tabs, the lists,
// the routed editors' closing rules, the protocol-change confirmations, the write-only secrets modal and the labels.
import test, { type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';
import type { ExternalCredential, NamedCredential, SecretState } from '../src/setup/credentials-api.ts';

const label = (el: FakeElement): string => el.text || el.children.map(label).join('');
const button = (root: FakeElement, name: string) => root.find('button').find(b => label(b) === name)!;
const link = (root: FakeElement, name: string) => root.find('a').find(a => label(a) === name)!;
const title = (d: FakeElement) => label(d.find('h2')[0]!);
const titled = (d: FakeElement, key: string) => title(d) === key || title(d).startsWith(`${key} `);
const openDialog = (root: FakeElement, key: string) => root.find('dialog').find(d => d.open && titled(d, key));
const flush = async () => { for (let i = 0; i < 12; i++) await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
const field = (d: FakeElement, suffix: string) => d.findAll(el => ['input', 'select'].includes(el.tag) && String(el.props.id ?? '').endsWith(suffix))[0]!;
const type = async (el: FakeElement, value: string) => { el.props.onInput({ target: { value } }); await flush(); };
const choose = async (el: FakeElement, value: string) => { el.props.onChange({ target: { value } }); await flush(); };
const submit = async (d: FakeElement) => { await d.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); };
const click = async (el: FakeElement) => { await el.props.onClick({ preventDefault() {}, button: 0 }); await flush(); };
const escape = async (d: FakeElement) => { await d.props.onCancel({ preventDefault() {} }); await flush(); };
const alerts = (d: FakeElement) => d.findAll(el => el.props.role === 'alert').map(label);
const marked = (root: FakeElement, attr: string) => root.findAll(el => el.props[attr] !== undefined);
const footer = (d: FakeElement, name: string) => button(d.find('footer')[0]!, name);

const nc = (over: Partial<NamedCredential> = {}): NamedCredential => ({
  name: 'Billing', label: 'Billing API', description: '', kind: 'SecuredEndpoint', calloutStatus: 'Enabled', generateAuthorizationHeader: true,
  allowMergeFieldsInHeader: false, allowMergeFieldsInBody: false, url: 'https://billing.example.com', externalCredential: 'BillingAuth',
  headers: [], principalType: '', protocol: '', username: '', revision: 1, secrets: [], ...over,
});
const legacy = () => nc({ name: 'Old', label: 'Old API', kind: 'Legacy', externalCredential: '', principalType: 'NamedUser', protocol: 'Password', username: 'svc', secrets: [{ name: 'Password', set: true }] });
const ec = (over: Partial<ExternalCredential> = {}): ExternalCredential => ({
  name: 'BillingAuth', label: 'Billing auth', description: '', protocol: 'Basic', parameters: [],
  principals: [{ name: 'Main', sequence: 1, permissionSet: 'Billing_Users', secrets: [{ name: 'Username', set: true }] }], revision: 1, usedBy: ['Billing'], ...over,
});
const marker = 'marker-secret-value-7Q';
const page = '/setup/named-credentials', externalPage = `${page}?tab=external`;
const editNamed = (name: string) => `${page}/${name}/edit`, editExternal = (name: string) => `/setup/external-credentials/${name}/edit`;

interface Options { named?: NamedCredential[]; external?: ExternalCredential[]; refuse?: (call: string, ApiError: any) => unknown; realApi?: boolean }
// Mounts a page or an editor after navigating through paths, as the app would. realApi sends the requests through
// api.ts and a mocked fetch instead of the request seam.
async function mountAt(ctx: TestContext, file: 'NamedCredentials' | 'NamedCredentialEditor' | 'ExternalCredentialEditor', paths: string[], options: Options = {}) {
  const server = await startServer(ctx);
  const { credentialsApi } = await server.ssrLoadModule('/src/setup/credentials-api.ts');
  const { ApiError } = await server.ssrLoadModule('/src/api.ts');
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const named = structuredClone(options.named ?? [nc(), legacy()]), external = structuredClone(options.external ?? [ec()]);
  const calls: { call: string; body?: any }[] = [];
  const apply = (states: SecretState[], body: Record<string, string | null>, onlySet: boolean) => {
    const out = states.filter(s => !(s.name in body));
    for (const [name, value] of Object.entries(body)) out.push({ name, set: value !== null });
    return onlySet ? out.filter(s => s.set) : out;
  };
  const request = async (path: string, method = 'GET', data?: any) => {
    const call = `${method} ${path}`;
    calls.push({ call, ...(data === undefined ? {} : { body: structuredClone(data) }) });
    const refusal = options.refuse?.(call, ApiError);
    if (refusal) throw refusal;
    const [, kind, raw, rest] = /^candidate\/(namedCredentials|externalCredentials)(?:\/([^/]+))?(.*)$/.exec(path)!;
    const rows: any[] = kind === 'namedCredentials' ? named : external;
    if (!raw) return structuredClone(method === 'GET' ? rows : data);
    const row = rows.find(r => r.name === decodeURIComponent(raw));
    if (!row) throw new ApiError(404, 'NOT_FOUND');
    if (method === 'DELETE') { rows.splice(rows.indexOf(row), 1); return undefined; }
    if (rest === '/secrets') row.secrets = apply(row.secrets, data, false);
    const principal = /^\/principals\/([^/]+)\/secrets$/.exec(rest);
    if (principal) { const p = row.principals.find((x: any) => x.name === decodeURIComponent(principal[1]!)); p.secrets = apply(p.secrets, data, true); }
    if (method === 'PATCH' && !rest) {
      const { confirmProtocolChange: _, principals, ...fields } = data;
      Object.assign(row, fields);
      if (principals) row.principals = principals.map((p: any) => ({ sequence: 1, permissionSet: '', ...p, secrets: row.principals.find((x: any) => x.name === p.name)?.secrets ?? [] }));
    }
    return structuredClone(row);
  };
  if (options.realApi) {
    ctx.mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
      const to = String(url).split('/services/data/v65.0/')[1];
      if (!to) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
      try {
        const out = await request(to, init?.method ?? 'GET', init?.body === undefined ? undefined : JSON.parse(String(init.body)));
        return out === undefined ? new Response(null, { status: 204 }) : Response.json(out);
      } catch (e: any) { return Response.json([{ errorCode: e.code, message: e.message }], { status: e.status }); }
    });
    await (await server.ssrLoadModule('/src/session.ts')).bootstrap();
  }
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as Record<string, unknown>, replaceState(state: Record<string, unknown>) { this.state = state; } } });
  for (const path of paths) await router.push(path);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  // Stands in for the RouterView, so the leave guards register on this route's record.
  const current = router.currentRoute.value, record = current.matched.at(-1)!;
  const props = { ...(options.realApi ? {} : { api: credentialsApi(request) }), ...(file === 'NamedCredentials' ? {} : current.params) };
  const shell = await mountSfc(`/src/setup/${file}.vue`, props, ctx, server, app => { app.use(router); app.provide(matchedRouteKey, Vue.computed(() => record)); });
  // Registered after mountSfc's unmount hook, so the leave guard still finds window when the editor unmounts.
  // One mount per test: a second mount's hooks would run after this one removed window and document.
  ctx.after(() => { delete (globalThis as any).window; });
  await flush();
  const editor = shell.root.find('dialog')[0]!;
  return { ...shell, calls, router, editor, path: () => router.currentRoute.value.fullPath, writes: () => calls.filter(c => !c.call.startsWith('GET')) };
}

test('the page and both editors have their own addresses; the editors are full-page forms', () => {
  const routes = appRoutes({ namedCredentials: { name: 'Page' }, namedCredentialEditor: { name: 'NC' }, externalCredentialEditor: { name: 'EC' } });
  const router = createRouter({ history: createMemoryHistory(), routes });
  const at = (path: string) => router.resolve(path);
  assert.deepEqual([at(page).meta, (at(page).matched.at(-1)!.components!.default as { name: string }).name], [{}, 'Page']);
  for (const [path, component, params] of [[`${page}/new`, 'NC', {}], [editNamed('A%2FB'), 'NC', { name: 'A/B' }],
    ['/setup/external-credentials/new', 'EC', {}], [editExternal('Auth'), 'EC', { name: 'Auth' }]] as const) {
    const found = at(path);
    assert.deepEqual([found.meta, (found.matched.at(-1)!.components!.default as { name: string }).name, found.params], [{ modal: 'full', kind: 'form' }, component, params], path);
  }
});

test('the lists follow the server order, and links open the editors at their addresses', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentials', [page], { named: [nc({ name: 'Zeta' }), legacy(), nc({ name: 'Alpha', calloutStatus: 'Disabled' })] });
  assert.deepEqual(m.calls.map(c => c.call), ['GET candidate/namedCredentials', 'GET candidate/externalCredentials']);
  const rows = marked(m.root, 'data-named');
  assert.deepEqual(rows.map(r => r.props['data-named']), ['Zeta', 'Old', 'Alpha']);
  assert.deepEqual(rows[1]!.find('td').map(label), ['Old API', 'setup.credentials.kind.Legacy', 'https://billing.example.com', 'setup.credentials.status.Enabled']);
  assert.deepEqual(marked(m.root, 'data-external')[0]!.find('td').map(label), ['Billing auth', 'setup.credentials.protocol.Basic', '1']);
  await click(link(m.root, 'Old'));
  assert.equal(m.path(), editNamed('Old'));
  await m.router.push(page);
  await click(link(m.root, 'setup.credentials.newNamed'));
  assert.equal(m.path(), `${page}/new`);
  await m.router.push(externalPage);
  await click(link(m.root, 'BillingAuth'));
  assert.equal(m.path(), editExternal('BillingAuth'));
  await m.router.push(externalPage);
  await click(link(m.root, 'setup.credentials.newExternal'));
  assert.equal(m.path(), '/setup/external-credentials/new');
});

test('an empty list says so in each tab', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentials', [page], { named: [], external: [] });
  const statuses = m.root.findAll(el => el.props.role === 'status').map(label);
  assert.ok(statuses.includes('setup.credentials.noNamed') && statuses.includes('setup.credentials.noExternal'));
});

test('the tabs follow the ARIA tab pattern, switch with the keyboard and keep the tab in the address', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentials', [page]);
  const tablist = m.root.findAll(el => el.props.role === 'tablist')[0]!;
  const tabs = tablist.findAll(el => el.props.role === 'tab'), panels = m.root.findAll(el => el.props.role === 'tabpanel');
  const shown = () => [tabs.map(x => x.props['aria-selected']), tabs.map(x => x.props.tabindex), panels.map(p => p.props.hidden)];
  assert.deepEqual(tabs.map(x => x.props['aria-controls']), panels.map(p => p.props.id));
  assert.deepEqual(panels.map(p => p.props['aria-labelledby']), tabs.map(x => x.props.id));
  assert.deepEqual(shown(), [['true', 'false'], [0, -1], [false, true]]);
  const key = async (name: string) => { let prevented = false; tablist.props.onKeydown({ key: name, preventDefault() { prevented = true; } }); await flush(); return prevented; };
  assert.equal(await key('ArrowRight'), true);
  assert.deepEqual(shown(), [['false', 'true'], [-1, 0], [true, false]]);
  assert.deepEqual([m.focused(), m.path()], [tabs[1], externalPage], 'focus follows the tab, and the address keeps it');
  await key('ArrowRight');
  assert.deepEqual([tabs[0]!.props['aria-selected'], m.path()], ['true', page], 'the last tab wraps to the first');
  await key('End'); assert.equal(m.focused(), tabs[1]);
  await key('Home'); assert.equal(m.focused(), tabs[0]);
  assert.equal(await key('a'), false, 'other keys are left alone');
  await click(tabs[1]!);
  assert.equal(m.path(), externalPage);
});

test('a reload keeps the tab', async ctx => {
  const reloaded = await mountAt(ctx, 'NamedCredentials', [externalPage]);
  assert.deepEqual(reloaded.root.findAll(el => el.props.role === 'tab').map(x => x.props['aria-selected']), ['false', 'true']);
});

test('an editor closes only from its X, Escape or a footer action, back to the tab it came from', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentialEditor', [page, editNamed('Billing')]);
  const d = m.editor;
  assert.equal(d.open, true);
  assert.equal(title(d), 'setup.credentials.editNamed Billing');
  assert.deepEqual([field(d, '-name').props.value, field(d, '-name').props.readonly, field(d, '-url').props.value], ['Billing', true, 'https://billing.example.com']);
  await d.props.onClick?.({ target: d }); await flush();
  assert.deepEqual([d.open, m.path()], [true, editNamed('Billing')], 'the backdrop does not close it');
  await escape(d);
  assert.equal(m.path(), page, 'Escape closes it');
  await m.router.push(editNamed('Billing'));
  await click(d.find('button').find(b => b.props['aria-label'] === 'action.close')!);
  assert.equal(m.path(), page, 'the X closes it');
  await m.router.push(editNamed('Billing'));
  await click(footer(d, 'action.cancel'));
  assert.equal(m.path(), page, 'Cancel closes it');
  await m.router.push(editNamed('Billing'));
  await type(field(d, '-label'), 'Changed');
  await escape(d);
  const leave = m.root.find('dialog').find(x => x.open && x !== d)!;
  assert.ok(leave, 'Escape with unsaved changes asks first');
  await click(button(leave, 'form.keepEditing'));
  assert.equal(m.path(), editNamed('Billing'));
  assert.deepEqual(m.writes(), [], 'nothing was saved');
});

test('an External Credential editor closes back to the External Credentials tab', async ctx => {
  const fromTab = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')]);
  await click(footer(fromTab.editor, 'action.cancel'));
  assert.equal(fromTab.path(), externalPage);
});

test('an External Credential editor opened by a direct link closes to the External Credentials tab', async ctx => {
  const deepLink = await mountAt(ctx, 'ExternalCredentialEditor', [editExternal('BillingAuth')]);
  await escape(deepLink.editor);
  assert.equal(deepLink.path(), externalPage);
});

test('an address naming no credential shows Page not found over the page', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentialEditor', [page, editNamed('Nope')]);
  assert.equal(title(m.editor), 'app.notFound');
  assert.equal(m.editor.find('form').length, 0);
  await click(footer(m.editor, 'action.close'));
  assert.equal(m.path(), page);
});

test('a Legacy credential keeps its fields, and a save that keeps Password asks nothing', async ctx => {
  const same = await mountAt(ctx, 'NamedCredentialEditor', [page, editNamed('Old')]);
  assert.deepEqual([field(same.editor, '-protocol').props.value, field(same.editor, '-username').props.value], ['Password', 'svc']);
  assert.equal(same.editor.findAll(el => String(el.props.id ?? '').endsWith('-external')).length, 0, 'no External Credential for a Legacy one');
  await type(field(same.editor, '-label'), 'Old API v2');
  await submit(same.editor);
  assert.equal(openDialog(same.root, 'setup.credentials.changeTitle'), undefined, 'an unchanged protocol asks nothing');
  assert.deepEqual(same.writes().map(c => [c.call, 'confirmProtocolChange' in c.body]), [['PATCH candidate/namedCredentials/Old', false]]);
  assert.equal(same.path(), page, 'a save closes to the page');
});

test('leaving Legacy Password asks before the password is cleared', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentialEditor', [page, editNamed('Old')]);
  await choose(field(m.editor, '-kind'), 'SecuredEndpoint');
  await choose(field(m.editor, '-external'), 'BillingAuth');
  await submit(m.editor);
  const confirm = openDialog(m.root, 'setup.credentials.changeTitle')!;
  assert.ok(confirm, 'leaving Legacy Password asks first');
  assert.deepEqual(m.writes(), [], 'nothing is sent before the answer');
  await click(button(confirm, 'setup.credentials.saveAndClear'));
  const sent = m.writes()[0]!;
  assert.deepEqual([sent.call, sent.body.confirmProtocolChange, sent.body.kind, sent.body.externalCredential, 'protocol' in sent.body],
    ['PATCH candidate/namedCredentials/Old', true, 'SecuredEndpoint', 'BillingAuth', false]);
  assert.equal(m.path(), page);
});

test('another External Credential protocol asks first; only the confirmation sends confirmProtocolChange', async ctx => {
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')]);
  await choose(field(m.editor, '-protocol'), 'Oauth');
  await submit(m.editor);
  let confirm = openDialog(m.root, 'setup.credentials.changeTitle')!;
  await click(button(confirm, 'form.keepEditing'));
  assert.deepEqual([confirm.open, m.path(), m.writes()], [false, editExternal('BillingAuth'), []], 'keep editing sends nothing');
  await submit(m.editor);
  confirm = openDialog(m.root, 'setup.credentials.changeTitle')!;
  await click(button(confirm, 'setup.credentials.saveAndClear'));
  assert.deepEqual(m.writes().map(c => [c.call, c.body.protocol, c.body.confirmProtocolChange]), [['PATCH candidate/externalCredentials/BillingAuth', 'Oauth', true]]);
  assert.equal(m.path(), externalPage);
});

// Main has a secret set, Spare has none. The test's t gives the key only, so a principal's remove button is found by its
// row: Main first, Spare second.
const twoPrincipals = () => [ec({ principals: [
  { name: 'Main', sequence: 1, permissionSet: '', secrets: [{ name: 'Username', set: true }] },
  { name: 'Spare', sequence: 2, permissionSet: '', secrets: [] },
] })];
const removePrincipal = (d: FakeElement, row: number) => d.find('button').filter(b => b.props['aria-label'] === 'setup.credentials.removePrincipalNamed')[row]!;

test('removing a principal without secrets asks nothing and sends no confirmation', async ctx => {
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')], { external: twoPrincipals() });
  await click(removePrincipal(m.editor, 1));
  await submit(m.editor);
  assert.equal(openDialog(m.root, 'setup.credentials.changeTitle'), undefined, 'nothing to clear, nothing to ask');
  assert.deepEqual(m.writes().map(c => [c.call, c.body.principals.map((p: any) => p.name), 'confirmProtocolChange' in c.body]),
    [['PATCH candidate/externalCredentials/BillingAuth', ['Main'], false]]);
});

test('removing a principal with secrets asks first; only the confirmation sends confirmProtocolChange', async ctx => {
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')], { external: twoPrincipals() });
  await click(removePrincipal(m.editor, 0));
  await submit(m.editor);
  const confirm = openDialog(m.root, 'setup.credentials.changeTitle')!;
  assert.deepEqual(confirm.find('p').map(label), ['setup.credentials.principalSecretsWillClear'], 'the principals message, not the protocol message');
  assert.deepEqual(m.writes(), [], 'nothing is sent before the answer');
  await click(button(confirm, 'setup.credentials.saveAndClear'));
  assert.deepEqual(m.writes().map(c => [c.call, c.body.principals.map((p: any) => p.name), c.body.confirmProtocolChange]),
    [['PATCH candidate/externalCredentials/BillingAuth', ['Spare'], true]]);
  assert.equal(m.path(), externalPage);
});

test('an External Credential save with the same protocol asks nothing and sends no confirmation', async ctx => {
  const label2 = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')]);
  await type(field(label2.editor, '-label'), 'Renamed label');
  await submit(label2.editor);
  assert.equal(openDialog(label2.root, 'setup.credentials.changeTitle'), undefined);
  assert.equal('confirmProtocolChange' in label2.writes()[0]!.body, false);
});

test('the server’s refusal reaches the editor through api.ts, and the editor stays open', async ctx => {
  const message = 'Changing the authentication protocol clears the secrets of every principal. Send confirmProtocolChange true to go on.';
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')], { realApi: true,
    refuse: (call, ApiError) => call === 'PATCH candidate/externalCredentials/BillingAuth' ? Object.assign(new ApiError(400, 'FIELD_INTEGRITY_EXCEPTION'), { message }) : undefined });
  assert.equal(field(m.editor, '-name').props.value, 'BillingAuth', 'loaded through api.ts');
  await choose(field(m.editor, '-protocol'), 'Custom');
  await submit(m.editor);
  await click(button(openDialog(m.root, 'setup.credentials.changeTitle')!, 'setup.credentials.saveAndClear'));
  assert.deepEqual([m.editor.open, m.path()], [true, editExternal('BillingAuth')]);
  assert.ok(alerts(m.editor).includes(message), alerts(m.editor).join());
});

test('delete asks first, names the Named Credentials that use it, shows a refusal, then closes to the page', async ctx => {
  let refuse = true;
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')], { refuse: (call, ApiError) => refuse && call.startsWith('DELETE')
    ? Object.assign(new ApiError(400, 'DELETE_FAILED'), { message: 'Cannot delete ExternalCredential BillingAuth: NamedCredential Billing uses it.' }) : undefined });
  await click(footer(m.editor, 'setup.credentials.delete'));
  const confirm = openDialog(m.root, 'setup.credentials.deleteTitle')!;
  assert.deepEqual(marked(confirm, 'data-used-by').flatMap(ul => ul.find('li').map(label)), ['Billing']);
  assert.equal(m.focused(), button(confirm, 'action.cancel'), 'the safe choice has focus');
  await click(footer(confirm, 'setup.credentials.delete'));
  assert.equal(confirm.open, true);
  assert.ok(alerts(confirm).some(a => a.includes('NamedCredential Billing uses it')));
  refuse = false;
  await click(footer(confirm, 'setup.credentials.delete'));
  assert.deepEqual([confirm.open, m.path()], [false, externalPage]);
  assert.equal(m.writes().filter(c => c.call === 'DELETE candidate/externalCredentials/BillingAuth').length, 2);
});

test('the password modal is write-only: empty inputs, Set or Not set, typed values only, Clear sends null', async ctx => {
  const m = await mountAt(ctx, 'NamedCredentialEditor', [page, editNamed('Old')]);
  const d = m.editor;
  assert.equal(label(marked(d, 'data-password-state')[0]!), 'setup.credentials.secretSet');
  await click(button(d, 'setup.credentials.setPassword'));
  const s = openDialog(m.root, 'setup.credentials.passwordTitle')!;
  const secret = () => s.find('input').filter(i => i.props.type === 'password');
  const save = () => footer(s, 'action.save');
  assert.deepEqual(secret().map(i => [i.props.value, i.props.autocomplete]), [['', 'new-password']], 'stored but never shown');
  assert.equal(label(marked(s, 'data-state')[0]!), 'setup.credentials.secretSet');
  assert.equal(save().props.disabled, true, 'nothing typed, nothing to save');
  await type(secret()[0]!, marker);
  assert.equal(save().props.disabled, false);
  await submit(s);
  assert.deepEqual(m.writes(), [{ call: 'PATCH candidate/namedCredentials/Old/secrets', body: { Password: marker } }]);
  assert.equal(secret()[0]!.props.value, '', 'emptied after the save');
  assert.deepEqual([label(marked(s, 'data-saved')[0]!), s.open], ['setup.credentials.secretsSaved', true]);
  s.find('input').find(i => i.props.type === 'checkbox')!.props.onChange({ target: { checked: true } }); await flush();
  assert.equal(secret()[0]!.props.disabled, true);
  await submit(s);
  assert.deepEqual(m.writes()[1], { call: 'PATCH candidate/namedCredentials/Old/secrets', body: { Password: null } });
  assert.equal(label(marked(s, 'data-state')[0]!), 'setup.credentials.secretNotSet');
  assert.equal(s.find('input').filter(i => i.props.type === 'checkbox').length, 0, 'nothing left to clear');
  await type(secret()[0]!, 'typed-then-closed');
  await click(footer(s, 'action.close'));
  assert.deepEqual([s.open, m.path()], [false, editNamed('Old')], 'the editor under it stays');
  assert.equal(label(marked(d, 'data-password-state')[0]!), 'setup.credentials.secretNotSet', 'the editor shows the new state');
  await click(button(d, 'setup.credentials.setPassword'));
  assert.equal(secret()[0]!.props.value, '', 'emptied on close');
  assert.equal(m.writes().length, 2);
  assert.ok(m.calls.every(c => !c.call.includes(marker)), 'no value in a URL');
  assert.ok(!JSON.stringify(m.calls.filter(c => !c.call.endsWith('/secrets'))).includes(marker));
});

test('a principal’s modal lists its protocol’s names and sends only what was typed', async ctx => {
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')]);
  await click(button(m.editor, 'setup.credentials.editSecrets'));
  const s = openDialog(m.root, 'setup.credentials.secretsTitle')!;
  assert.equal(title(s), 'setup.credentials.secretsTitle Main');
  const rows = () => marked(s, 'data-secret');
  assert.deepEqual(rows().map(r => [r.props['data-secret'], label(marked(r, 'data-state')[0]!)]),
    [['Username', 'setup.credentials.secretSet'], ['Password', 'setup.credentials.secretNotSet']]);
  assert.deepEqual(s.find('input').filter(i => i.props.type === 'password').map(i => i.props.value), ['', '']);
  await type(rows()[1]!.find('input')[0]!, marker);
  await submit(s);
  assert.deepEqual(m.writes(), [{ call: 'PATCH candidate/externalCredentials/BillingAuth/principals/Main/secrets', body: { Password: marker } }]);
  assert.deepEqual(rows().map(r => label(marked(r, 'data-state')[0]!)), ['setup.credentials.secretSet', 'setup.credentials.secretSet']);
  assert.ok(m.calls.every(c => !c.call.includes(marker)));
});

test('a Custom principal takes new names, but not an AuthParameter’s or an invalid one', async ctx => {
  const m = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')], { external: [ec({ protocol: 'Custom',
    parameters: [{ type: 'AuthParameter', name: 'Region', value: 'eu', sequence: null }], principals: [{ name: 'Main', sequence: 1, permissionSet: '', secrets: [{ name: 'ApiKey', set: true }] }] })] });
  await click(button(m.editor, 'setup.credentials.editSecrets'));
  const s = openDialog(m.root, 'setup.credentials.secretsTitle')!;
  const add = async (value: string) => { await type(field(s, '-new'), value); await click(button(s, 'setup.credentials.addSecret')); };
  await add('region');
  assert.deepEqual(alerts(s), ['setup.credentials.secretNameTaken']);
  await add('9bad');
  assert.deepEqual(alerts(s), ['setup.credentials.secretNameInvalid']);
  await add('Token');
  assert.deepEqual(marked(s, 'data-secret').map(r => r.props['data-secret']), ['ApiKey', 'Token']);
  await type(marked(s, 'data-secret')[1]!.find('input')[0]!, 'tok-value');
  await submit(s);
  assert.deepEqual(m.writes(), [{ call: 'PATCH candidate/externalCredentials/BillingAuth/principals/Main/secrets', body: { Token: 'tok-value' } }]);
});

function assertLabelled(root: FakeElement) {
  const fields = root.findAll(el => ['input', 'select', 'textarea'].includes(el.tag));
  assert.ok(fields.length > 10, `saw ${fields.length}`);
  for (const el of fields) {
    assert.ok(el.props.id, `${el.tag} ${el.props.type ?? ''} has an id`);
    assert.equal(root.findAll(l => l.tag === 'label' && l.props.for === el.props.id).length, 1, `label for ${el.props.id}`);
  }
}

test('every field of a new Named Credential has its own label', async ctx => {
  const named = await mountAt(ctx, 'NamedCredentialEditor', [page, `${page}/new`]);
  assert.equal(field(named.editor, '-name').props.readonly, false, 'a new credential takes a name');
  await click(button(named.root, 'setup.credentials.addHeader'));
  assertLabelled(named.root);
});

test('every field of an External Credential and its secrets modal has its own label', async ctx => {
  const external = await mountAt(ctx, 'ExternalCredentialEditor', [externalPage, editExternal('BillingAuth')]);
  await click(button(external.root, 'setup.credentials.addParameter'));
  await click(button(external.root, 'setup.credentials.editSecrets'));
  assertLabelled(external.root);
});
