// Setup → Failed flow interviews, mounted: what the page and the detail request, and how the modals open and close.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import type { FlowFailuresApi } from '../src/setup/flow-failures-api.ts';
import type { FlowFailuresState } from '../src/setup/flow-failures.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';
import { entry, page, flows, make, deferred, refusal, settle, ids } from './support/flow-failures.ts';

const label = (el: FakeElement): string => el.text || el.children.map(label).join('');
const button = (root: FakeElement, name: string) => root.find('button').find(b => label(b) === name)!;
const listPage = '/setup/flow-failures', editor = `${listPage}?errorEmail=edit`;
// The page or the detail at its real address, with route modals installed and every request recorded.
async function mountAt(ctx: Parameters<typeof mountSfc>[2], path: string, props: Record<string, unknown>, component = 'FlowFailures', answer: (path: string) => unknown = () => undefined) {
  const requests: string[] = [];
  ctx.mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
    const at = String(url).split('/services/data/v65.0/')[1];
    if (!at) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    requests.push(`${init?.method ?? 'GET'} ${at}`);
    const given = answer(at);
    if (given instanceof Response) return given;
    return Response.json(given ?? (at === 'candidate/flows' ? flows : at === 'candidate/flowErrorEmail' ? { recipients: [] } : /flowFailures\//.test(at) ? entry('a') : page(['a', 'b'])));
  });
  const server = await startServer(ctx);
  const session = await server.ssrLoadModule('/src/session.ts');
  await session.bootstrap();
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const history = { state: {} as Record<string, unknown>, replaceState(state: Record<string, unknown>) { this.state = state; } };
  installRouteModals(router, { describe: async () => ({ fields: [] }), history });
  for (const step of path.split(' ')) await router.push(step);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  // Stands in for the RouterView, so the leave guards register on this route's record.
  const record = router.currentRoute.value.matched.at(-1)!;
  const live = Vue.reactive({ ...props });
  const shell = await mountSfc(`/src/setup/${component}.vue`, live, ctx, server, app => { app.use(router); app.provide(matchedRouteKey, Vue.computed(() => record)); });
  ctx.after(() => { delete (globalThis as any).window; });
  await settle();
  const address = () => router.currentRoute.value.fullPath;
  return { ...shell, router, history, session, requests, live, address };
}
const mountPage = (ctx: Parameters<typeof mountSfc>[2], state: FlowFailuresState, path = listPage) => mountAt(ctx, path, { flow: '', state });
const formOf = (root: FakeElement) => {
  const dialogs = root.find('dialog'), at = dialogs.findIndex(d => d.find('form').length), dialog = dialogs[at]!;
  return { dialog, leave: dialogs[at + 1]!, radios: () => dialog.find('input'), typed: () => dialog.find('textarea')[0]!,
    x: () => dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!,
    submit: async () => { await dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await settle(); } };
};
const withRecipients = async (over: Partial<FlowFailuresApi> = {}) => { const state = make(over); await Promise.all([state.load(), state.loadRecipients()]); return state; };

test('the page loads the filtered entries, the flows and the recipients on its own', async ctx => {
  const { requests, root } = await mountAt(ctx, `${listPage}?flow=Intake`, { flow: 'Intake' });
  assert.deepEqual([...requests].sort(), ['GET candidate/flowErrorEmail', 'GET candidate/flowFailures?flow=Intake', 'GET candidate/flows']);
  assert.equal(root.find('tr').length, 3);
});

test('a changed flow in the address loads that flow’s entries', async ctx => {
  const { requests, live } = await mountAt(ctx, listPage, { flow: '' });
  requests.length = 0;
  live.flow = 'Intake'; await settle();
  assert.deepEqual(requests, ['GET candidate/flowFailures?flow=Intake']);
});

test('closing the detail over the page refreshes the entries', async ctx => {
  const { requests, router } = await mountAt(ctx, `${listPage}?flow=Intake`, { flow: 'Intake' });
  await router.push(`${listPage}/a`); await settle();
  requests.length = 0;
  await router.push(`${listPage}?flow=Intake`); await settle();
  assert.deepEqual(requests, ['GET candidate/flowFailures?flow=Intake']);
});

test('a detail opened by its link fetches its entry; a 404 is not found and another error offers a retry', async ctx => {
  let answer: unknown = Response.json([{ errorCode: 'INSUFFICIENT_ACCESS', message: 'No' }], { status: 403 });
  const { requests, root } = await mountAt(ctx, `${listPage}/a`, { id: 'a' }, 'FlowFailureDetail', () => answer);
  assert.deepEqual(requests, ['GET candidate/flowFailures/a']);
  assert.ok(button(root, 'app.retry'));
  assert.ok(!label(root).includes('app.notFound'));
  answer = undefined;
  await button(root, 'app.retry').props.onClick(); await settle();
  assert.ok(label(root).includes('0 recipients'));
  assert.equal(requests.length, 2);
});

test('a detail whose entry is gone shows the not-found message', async ctx => {
  const { root } = await mountAt(ctx, `${listPage}/a`, { id: 'a' }, 'FlowFailureDetail', () => Response.json([{ errorCode: 'NOT_FOUND', message: 'Log entry not found' }], { status: 404 }));
  assert.ok(label(root).includes('app.notFoundHint'));
  assert.equal(button(root, 'app.retry'), undefined);
});

test('a detail shows the entry the list holds without fetching it', async ctx => {
  const state = await withRecipients();
  const { requests, root } = await mountAt(ctx, `${listPage} ${listPage}/a`, { id: 'a', state }, 'FlowFailureDetail');
  assert.deepEqual(requests, []);
  assert.ok(label(root).includes('0 recipients'));
});

test('Retry updates the tab’s title also when the list holds the entry by then', async ctx => {
  const state = make();
  const { root } = await mountAt(ctx, `${listPage}/a`, { id: 'a', state }, 'FlowFailureDetail', () => Response.json([{ errorCode: 'INSUFFICIENT_ACCESS', message: 'No' }], { status: 403 }));
  const document = (globalThis as any).document;
  Object.assign(document, { title: '', getElementById: () => null, querySelectorAll: () => [{ querySelector: () => ({ textContent: label(root.querySelector('[data-modal-title]')!) }) }] });
  await state.load();
  await button(root, 'app.retry').props.onClick(); await settle();
  assert.match(document.title, /Case_Notify/);
});

test('the recipients form sends [] for the last modifier and the typed addresses for a list', async ctx => {
  const sent: string[][] = [];
  let refuse = false;
  const state = await withRecipients({ recipients: async () => ['a@example.com'], setRecipients: async list => { sent.push(list); if (refuse) throw refusal(400, 'INVALID_INPUT', 'Refused address'); return list; } });
  const { root } = await mountPage(ctx, state);
  const { dialog, radios, typed, submit } = formOf(root);
  const open = async () => { button(root, 'setup.flowFailures.change').props.onClick(); await settle(); };
  await open();
  assert.equal(dialog.open, true);
  assert.deepEqual(radios().map(r => r.props.checked), [false, true], 'the form starts from the stored choice');
  assert.equal(typed().props.value, 'a@example.com');
  radios()[0]!.props.onChange(); await Vue.nextTick();
  await submit();
  assert.deepEqual([sent, dialog.open, state.recipients], [[[]], false, []]);
  await open();
  radios()[1]!.props.onChange(); await Vue.nextTick();
  assert.equal(button(dialog, 'action.save').props.disabled, true, 'a list needs an address');
  await submit();
  assert.equal(sent.length, 1);
  typed().props.onInput({ target: { value: ' b@example.com \n\n c@example.com' } }); await Vue.nextTick();
  refuse = true; await submit();
  assert.equal(dialog.open, true, 'a refusal keeps the form open');
  assert.ok(dialog.find('p').some(p => p.props.role === 'alert' && label(p) === 'Refused address'));
  assert.equal(typed().props.value, ' b@example.com \n\n c@example.com');
  refuse = false; await submit();
  assert.deepEqual([sent.at(-1), dialog.open], [['b@example.com', 'c@example.com'], false]);
});

test('the recipients form has its own address, which keeps the flow filter', async ctx => {
  const state = await withRecipients();
  const { root, address, router, history, requests } = await mountPage(ctx, state, `${listPage}?flow=Intake`);
  const { dialog, x } = formOf(root);
  assert.equal(dialog.open, false);
  button(root, 'setup.flowFailures.change').props.onClick(); await settle();
  assert.deepEqual([dialog.open, address()], [true, `${listPage}?flow=Intake&errorEmail=edit`]);
  router.back(); await settle();
  assert.deepEqual([dialog.open, address()], [false, `${listPage}?flow=Intake`], 'Back closes it');
  button(root, 'setup.flowFailures.change').props.onClick(); await settle();
  const replace = ctx.mock.method(router, 'replace');
  history.state = { ...history.state, back: `${listPage}?flow=Intake` };
  x().props.onClick(); await settle();
  assert.deepEqual([dialog.open, address(), replace.mock.callCount()], [false, `${listPage}?flow=Intake`, 0], 'the X goes back to the page before it');
  assert.deepEqual(requests, [], 'opening and closing the form reloads nothing');
});

test('a link to the recipients form opens it once the setting has loaded, and Cancel leaves the page', async ctx => {
  const answer = deferred<string[]>();
  const state = make({ recipients: () => answer.promise });
  await state.load();
  const loading = state.loadRecipients();
  const { root, address } = await mountPage(ctx, state, editor);
  const { dialog, typed } = formOf(root);
  assert.equal(dialog.open, false);
  answer.resolve(['a@example.com']); await loading; await settle();
  assert.deepEqual([dialog.open, typed().props.value], [true, 'a@example.com']);
  button(dialog, 'action.cancel').props.onClick(); await settle();
  assert.deepEqual([dialog.open, address()], [false, listPage]);
});

test('the recipients form waits for an entry opened before the setting had loaded', async ctx => {
  const answer = deferred<string[]>();
  const state = make({ recipients: () => answer.promise });
  await state.load();
  const loading = state.loadRecipients();
  const { root, address, router } = await mountPage(ctx, state, editor);
  const { dialog, typed } = formOf(root);
  await router.push(`${listPage}/a`); await settle();
  answer.resolve(['a@example.com']); await loading; await settle();
  assert.deepEqual([dialog.open, address()], [false, `${listPage}/a`], 'the entry stays on top');
  router.back(); await settle();
  assert.deepEqual([dialog.open, address(), typed().props.value], [true, editor, 'a@example.com']);
});

test('leaving the changed recipients form asks first, by the X or Back; Cancel does not ask', async ctx => {
  const state = await withRecipients();
  const { root, address, router } = await mountPage(ctx, state);
  const { dialog, leave, radios, x } = formOf(root);
  const change = async () => { button(root, 'setup.flowFailures.change').props.onClick(); await settle(); radios()[1]!.props.onChange(); await Vue.nextTick(); };
  const [, keep, discard] = leave.find('button');
  await change();
  x().props.onClick(); await settle();
  assert.deepEqual([dialog.open, leave.open], [true, true]);
  await keep!.props.onClick(); await settle();
  assert.deepEqual([dialog.open, address()], [true, editor], 'Keep editing keeps the form');
  router.back(); await settle();
  assert.equal(leave.open, true);
  await keep!.props.onClick(); await settle();
  assert.deepEqual([dialog.open, address()], [true, editor]);
  router.back(); await settle();
  await discard!.props.onClick(); await settle();
  assert.deepEqual([dialog.open, address()], [false, listPage]);
  await change();
  button(dialog, 'action.cancel').props.onClick(); await settle();
  assert.deepEqual([dialog.open, leave.open, address()], [false, false, listPage]);
});

test('a session that ends is not held by the changed recipients form', async ctx => {
  const { root, address, router, session } = await mountPage(ctx, await withRecipients(), editor);
  const { dialog, leave, radios } = formOf(root);
  assert.equal(dialog.open, true);
  radios()[1]!.props.onChange(); await Vue.nextTick();
  session.endSession();
  void router.push('/signed-out'); await settle();
  assert.deepEqual([leave.open, address()], [false, '/signed-out']);
});

test('deleting a failed interview confirms first on Cancel, then moves the focus to the page heading', async ctx => {
  const removed: string[] = [];
  const state = await withRecipients({ remove: async id => { removed.push(id); } });
  const { root, focused } = await mountPage(ctx, state);
  const heading = root.find('h1')[0]!, opener = button(root, 'setup.delete');
  (globalThis as any).document.querySelector = (selector: string) => selector === 'main h1' ? heading : null;
  Object.defineProperty(opener, 'isConnected', { get: () => root.find('button').includes(opener) });
  opener.focus();
  opener.props.onClick(); await Vue.nextTick();
  const confirm = root.find('dialog').find(d => d.open)!;
  assert.equal(focused(), button(confirm, 'action.cancel'));
  assert.deepEqual(removed, []);
  await button(confirm, 'setup.delete').props.onClick(); await Vue.nextTick();
  assert.deepEqual([removed, confirm.open, ids(state)], [['a'], false, ['b']]);
  assert.ok(focused() === heading, 'the row and its button are gone');
});

test('choosing a flow changes the address', async ctx => {
  const state = make();
  await Promise.all([state.load(), state.loadFlows()]);
  const { root, address } = await mountPage(ctx, state);
  const choose = (value: string) => root.find('select')[0]!.props.onChange({ target: { value } });
  await choose('Intake');
  assert.equal(address(), `${listPage}?flow=Intake`);
  await choose('');
  assert.equal(address(), listPage);
});
