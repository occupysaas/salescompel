// Setup → Email access, mounted: what the page shows and requests, and how the level is changed in its modal.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import * as Vue from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { ACCESS_LEVELS, explainKey, levelKey } from '../src/setup/email-deliverability-api.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const label = (el: FakeElement): string => el.text || el.children.map(label).join('');
const button = (root: FakeElement, name: string) => root.find('button').find(b => label(b) === name)!;
const flush = async () => { for (let i = 0; i < 6; i++) await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
const page = '/setup/email-deliverability', editor = `${page}?accessLevel=edit`;
const at = 'candidate/emailDeliverability';
type Settings = { accessLevel: string; bounceMailbox: boolean };
type Answer = (method: string, body: string | undefined) => Response | undefined;

// A server that stores what a PUT sends, unless refuse answers instead.
function levels(initial: Settings, refuse: Answer = () => undefined) {
  let stored = { ...initial };
  return (method: string, body: string | undefined): Response => {
    const refused = refuse(method, body);
    if (refused) return refused;
    if (method === 'PUT') stored = { ...stored, accessLevel: JSON.parse(body!).accessLevel };
    return Response.json(stored);
  };
}
async function mountAt(ctx: Parameters<typeof mountSfc>[2], path: string, answer: (method: string, body: string | undefined) => Response) {
  const requests: { call: string; body?: string }[] = [];
  ctx.mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
    const to = String(url).split('/services/data/v65.0/')[1];
    if (!to) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    const method = init?.method ?? 'GET', body = init?.body === undefined ? undefined : String(init.body);
    requests.push({ call: `${method} ${to}`, ...(body === undefined ? {} : { body }) });
    if (to === 'candidate/email/settings') return Response.json({ enabled: true, sendEmail: true });
    return to === at ? answer(method, body) : Response.json([{ errorCode: 'NOT_FOUND' }], { status: 404 });
  });
  const server = await startServer(ctx);
  const session = await server.ssrLoadModule('/src/session.ts');
  await session.bootstrap();
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const history = { state: {} as Record<string, unknown>, replaceState(state: Record<string, unknown>) { this.state = state; } };
  installRouteModals(router, { describe: async () => ({ fields: [] }), history });
  await router.push(path);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  const record = router.currentRoute.value.matched.at(-1)!;
  const shell = await mountSfc('/src/setup/EmailDeliverability.vue', {}, ctx, server, app => { app.use(router); app.provide(matchedRouteKey, Vue.computed(() => record)); });
  ctx.after(() => { delete (globalThis as any).window; });
  await flush();
  const dialogs = shell.root.find('dialog'), dialog = dialogs.find(d => d.find('form').length)!;
  return {
    ...shell, router, requests, dialog, server, address: () => router.currentRoute.value.fullPath,
    current: () => label(shell.root.find('strong')[0]!),
    mailbox: () => label(shell.root.findAll(el => el.props['data-mailbox'] !== undefined)[0]!),
    radios: () => dialog.find('input'),
    choose: async (i: number) => { dialog.find('input')[i]!.props.onChange(); await Vue.nextTick(); },
    note: () => !!label(dialog.findAll(el => el.props['data-lower'] !== undefined)[0]!),
    alert: () => dialog.find('p').filter(p => p.props.role === 'alert').map(label),
    submit: async () => { await dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); },
  };
}

test('the page shows the stored level and that no bounce mailbox is set up', async ctx => {
  const m = await mountAt(ctx, page, levels({ accessLevel: 'all', bounceMailbox: false }));
  assert.deepEqual(m.requests.map(r => r.call), [`GET ${at}`]);
  assert.equal(m.current(), 'setup.emailDeliverability.level.all');
  assert.equal(m.mailbox(), 'setup.emailDeliverability.mailboxOff');
  assert.equal(m.dialog.open, false);
});

test('the page says when a bounce mailbox is set up', async ctx => {
  const m = await mountAt(ctx, page, levels({ accessLevel: 'none', bounceMailbox: true }));
  assert.equal(m.current(), 'setup.emailDeliverability.level.none');
  assert.equal(m.mailbox(), 'setup.emailDeliverability.mailboxOn');
});

test('Change opens the modal at its own address', async ctx => {
  const m = await mountAt(ctx, page, levels({ accessLevel: 'all', bounceMailbox: false }));
  await button(m.root, 'setup.emailDeliverability.change').props.onClick(); await flush();
  assert.deepEqual([m.dialog.open, m.address()], [true, editor]);
});

test('saving sends exactly the chosen level, closes the modal and shows the new level', async ctx => {
  const m = await mountAt(ctx, editor, levels({ accessLevel: 'all', bounceMailbox: false }));
  assert.equal(m.dialog.open, true);
  assert.deepEqual(m.radios().map(r => r.props.checked), [false, false, true], 'the form starts from the stored level');
  assert.equal(button(m.dialog, 'action.save').props.disabled, true, 'the stored level is nothing to save');
  await m.choose(1);
  assert.equal(button(m.dialog, 'action.save').props.disabled, false);
  await m.submit();
  assert.deepEqual(m.requests.filter(r => r.call.startsWith('PUT')), [{ call: `PUT ${at}`, body: '{"accessLevel":"system"}' }]);
  assert.deepEqual([m.dialog.open, m.address()], [false, page]);
  assert.equal(m.current(), 'setup.emailDeliverability.level.system');
});

test('lowering the level warns that waiting email won’t be sent; raising it does not', async ctx => {
  const all = await mountAt(ctx, editor, levels({ accessLevel: 'all', bounceMailbox: false }));
  assert.equal(all.note(), false);
  await all.choose(1); assert.equal(all.note(), true, 'all → system');
  await all.choose(0); assert.equal(all.note(), true, 'all → none');
  await all.choose(2); assert.equal(all.note(), false, 'back to the stored level');
});

test('raising the level shows no warning', async ctx => {
  const system = await mountAt(ctx, editor, levels({ accessLevel: 'system', bounceMailbox: false }));
  await system.choose(2); assert.equal(system.note(), false, 'system → all');
  await system.choose(0); assert.equal(system.note(), true, 'system → none');
});

test('a refused save keeps the modal open with the reason, and the stored level stays', async ctx => {
  let refusal: Response | undefined = Response.json([{ errorCode: 'INSUFFICIENT_ACCESS', message: 'Not allowed' }], { status: 403 });
  const m = await mountAt(ctx, editor, levels({ accessLevel: 'all', bounceMailbox: false }, method => method === 'PUT' ? refusal : undefined));
  await m.choose(1);
  await m.submit();
  assert.equal(m.dialog.open, true);
  assert.deepEqual(m.alert(), ['setup.emailDeliverability.noAccess']);
  assert.equal(m.current(), 'setup.emailDeliverability.level.all');
  refusal = Response.json([{ errorCode: 'INVALID_INPUT', message: 'accessLevel must be none, system or all' }], { status: 400 });
  await m.submit();
  assert.deepEqual(m.alert(), ['accessLevel must be none, system or all'], 'the server’s own words reach the modal');
  assert.equal(m.dialog.open, true);
  refusal = undefined;
  await m.submit();
  assert.deepEqual([m.dialog.open, m.current()], [false, 'setup.emailDeliverability.level.system']);
});

test('a failed load offers Retry, which loads again', async ctx => {
  let fail = true;
  const settings = levels({ accessLevel: 'all', bounceMailbox: false });
  const m = await mountAt(ctx, page, (method, body) => fail ? Response.json([{ errorCode: 'UNKNOWN_EXCEPTION' }], { status: 500 }) : settings(method, body));
  assert.ok(m.root.findAll(el => el.props.role === 'alert').length > 0);
  assert.equal(m.root.find('strong').length, 0);
  fail = false;
  await button(m.root, 'app.retry').props.onClick(); await flush();
  assert.deepEqual(m.requests.map(r => r.call), [`GET ${at}`, `GET ${at}`]);
  assert.equal(m.current(), 'setup.emailDeliverability.level.all');
});

test('every new message exists in all five catalogs, and Hebrew has its own words', async () => {
  const read = async (code: string): Promise<Record<string, string>> => JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
  const english = await read('en_US');
  const named = ['title', 'homeHint', 'hint', 'current', 'change', 'bounceTitle', 'mailboxOn', 'mailboxOff', 'editTitle', 'choose', 'lowerWarning', 'noAccess'].map(k => `setup.emailDeliverability.${k}`);
  const bounce = ['title', 'text', 'address', 'date', 'reason', 'byTemplate', 'confirm', 'noAccess'].map(k => `email.bounce.${k}`);
  const keys = [...new Set([...named, ...ACCESS_LEVELS.map(levelKey), ...ACCESS_LEVELS.map(explainKey), ...bounce,
    ...Object.keys(english).filter(k => k.startsWith('setup.emailDeliverability.') || k.startsWith('email.bounce.'))])];
  const hebrew = await read('iw');
  for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
    const catalog = await read(code);
    for (const key of keys) assert.ok(typeof catalog[key] === 'string' && catalog[key]!.trim() !== '', `${code}: ${key}`);
  }
  for (const key of keys) assert.notEqual(hebrew[key], english[key], `iw: ${key}`);
});

test('Email access is a page of its own', () => {
  const marker = { name: 'EmailDeliverability' };
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ emailDeliverability: marker }) });
  const found = router.resolve(page);
  assert.equal(found.matched.at(-1)!.components!.default, marker);
  assert.equal(found.matched.at(-1)!.meta.modal, undefined, 'not a modal');
});

test('X and Escape both confirm before discarding unsaved email-deliverability changes', async ctx => {
  const m = await mountAt(ctx, editor, levels({ accessLevel: 'all', bounceMailbox: false }));
  await m.choose(1);
  for (const action of ['X', 'Escape']) {
    if (action === 'X') m.dialog.find('button')[0]!.props.onClick();
    else m.dialog.props.onCancel({ preventDefault() {} });
    await flush();
    const confirm = m.root.find('dialog').find(d => d.open && d !== m.dialog);
    assert.ok(confirm, action);
    button(confirm, 'form.keepEditing')!.props.onClick();
    await flush();
    assert.equal(m.dialog.open, true);
  }
});

test('saving a new level invalidates the session email settings', async ctx => {
  const m = await mountAt(ctx, editor, levels({ accessLevel: 'all', bounceMailbox: true }));
  const { loadEmailSettings } = await m.server.ssrLoadModule('/src/records/email-state.ts');
  await loadEmailSettings();
  await loadEmailSettings();
  await m.choose(1);
  await m.submit();
  await loadEmailSettings();
  assert.equal(m.requests.filter(r => r.call === 'GET candidate/email/settings').length, 2);
});
