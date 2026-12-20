import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test, { type TestContext } from 'node:test';
import { computed, nextTick, reactive } from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const base = 'candidate/screenFlows';
const saved = base + '/-/runs';
const list = saved + '?status=paused';
const row = { id: 'run/1', flowName: 'Visit', flowLabel: 'Visit a customer', reason: '<b>Tomorrow</b>',
  recordId: 'record', revision: 4, updatedAt: '2026-11-01T01:15:00Z', expiresAt: '2027-01-30T01:15:00Z' };
const run = { id: row.id, flowLabel: row.flowLabel, recordId: row.recordId, revision: 4, status: 'paused',
  resumed: false, changed: false, pausedText: null, screen: null };
const resumed = { ...run, revision: 5, status: 'running', resumed: true, screen: { fields: [], last: true, back: false, pause: true } };
const ok = Response.json.bind(Response);
const denied = (code: string, status: number) => ok([{ errorCode: code }], { status });
const settle = async () => { await new Promise(done => setImmediate(done)); await nextTick(); };
const findButton = (root: FakeElement, name: string) => root.find('button').find(el => el.text === name);
const value = (el: FakeElement): string => el.text + el.children.map(value).join('');
const messages = JSON.parse(readFileSync(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8'));

async function setup(t: TestContext, path: string, reply: (path: string, method: string, body: any) => Response | Promise<Response>) {
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', structuredClone(messages));
  const calls: string[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url.endsWith('/session/token')) return ok({ accessToken: 'test', expiresIn: 3600, user: { locale: 'de_DE', timeZone: 'America/New_York' } });
    if (url.endsWith('/session/logout')) return new Response(null, { status: 204 });
    const path = url.replace('/services/data/v65.0/', '');
    calls.push(init.method + ' ' + path);
    return reply(path, init.method!, init.body && JSON.parse(String(init.body)));
  });
  await session.bootstrap(); t.after(session.signOut);
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const modals = await server.ssrLoadModule('/src/app/route-modal.ts');
  modals.installRouteModals(router, { history: { state: {}, replaceState(state: object) { this.state = state; } } });
  await router.push(path);
  const mount = (component: string, props = {}, scope = t) => mountSfc(component, props, scope, server, app => {
    app.use(router); app.provide(matchedRouteKey, computed(() => router.currentRoute.value.matched.at(-1)!));
  });
  return { server, router, modals, calls, mount };
}

test('record flow disclosure waits for the paused count, encodes both link parts and closes on Escape', async t => {
  let resolveCount!: (response: Response) => void;
  const fixture = await setup(t, '/o/Account', path => path === base ? ok({ flows: [{ name: 'A/B?', label: 'My flow' }] }) :
    new Promise(resolve => { resolveCount = resolve; }));
  const detail = '/r/Account/123';
  await fixture.router.push(detail);
  const { root, focused } = await fixture.mount('/src/flows/RunFlowMenu.vue', { recordId: 'x/y ?#&' });
  assert.equal(root.find('button').length, 0);
  resolveCount(ok({ runs: [row] })); await settle();
  const button = findButton(root, 'Run flow')!;
  button.props.onClick(); await nextTick();
  const [link, paused] = root.find('a');
  assert.equal(link.props.href, '/flow/A%2FB%3F?recordId=x%2Fy%20%3F%23%26');
  assert.equal(value(link), 'My flow');
  assert.equal(paused.props.href, '/paused-flows'); assert.match(value(paused), /Paused flows.*1/);
  link.focus();
  let target: FakeElement | null = link;
  while (target && !target.props.onKeydown) target = target.parent;
  let prevented = false;
  target!.props.onKeydown({ key: 'Escape', preventDefault() { prevented = true; }, stopPropagation() {} });
  await nextTick();
  assert.equal(prevented, true); assert.equal(button.props['aria-expanded'], false); assert.equal(focused(), button);
  await fixture.router.push(link.props.href);
  await fixture.router.replace('/flow-run/123');
  assert.deepEqual(fixture.modals.layers.value, { page: '/o/Account', detail });
  await fixture.modals.useRouteModal().close();
  assert.equal(fixture.router.currentRoute.value.fullPath, detail);
});

for (const mode of ['empty', 'menu failure', 'paused count failure', 'zero paused', 'paused only', 'converted lead']) {
  test('record actions survive the flow menu case ' + mode, async t => {
    const { mount, server, calls } = await setup(t, '/r/Account/123', path => {
      if (path === base) return mode === 'menu failure' ? denied('SERVER_UNAVAILABLE', 500) :
        ok({ flows: mode === 'empty' || mode === 'paused only' ? [] : [{ name: 'Visit', label: 'Visit' }] });
      if (path === list) return mode === 'paused count failure' ? denied('SERVER_UNAVAILABLE', 500) : ok({ runs: mode === 'zero paused' || mode === 'empty' ? [] : [row] });
      return ok({ records: [] });
    });
    const { RecordState } = await server.ssrLoadModule('/src/records/record-state.ts');
    const state = reactive(Object.assign(new RecordState(), { object: mode === 'converted lead' ? 'Lead' : 'Thing',
      id: '123', record: { IsConverted: mode === 'converted lead' }, description: { fields: [], deletable: true } }));
    const { root } = await mount('/src/records/RecordView.vue', { state }); await settle();
    assert.ok(findButton(root, 'Delete record'));
    const menu = findButton(root, 'Run flow');
    if (mode === 'zero paused') {
      menu!.props.onClick(); await nextTick();
      assert.ok(root.find('a').some(el => el.props.href === '/flow/Visit?recordId=123'));
      assert.ok(!root.find('a').some(el => el.props.href === '/paused-flows'));
    } else if (mode === 'paused only') {
      menu!.props.onClick(); await nextTick();
      const links = root.find('a').filter(el => /^\/(flow|paused-flows)/.test(String(el.props.href)));
      assert.deepEqual(links.map(el => el.props.href), ['/paused-flows']);
    } else assert.equal(menu, undefined);
    if (mode === 'converted lead') assert.ok(!calls.includes('GET ' + base));
  });
}

for (const action of ['close', 'finish', 'pause']) {
  test('paused flows resumes over the list and refreshes rows after ' + action, async t => {
    let rows = [row];
    const runPath = saved + '/run%2F1';
    const fixture = await setup(t, '/paused-flows', (path, method, body) => {
      if (path === list) return ok({ runs: rows });
      if (path === runPath) return ok(action === 'close' ? resumed : run);
      if (path === runPath + '/resume') { assert.deepEqual(body, { revision: 4 }); return ok(resumed); }
      if (path === runPath + '/next') { rows = []; return ok({ ...resumed, status: 'finished', screen: null }); }
      if (path === runPath + '/pause') { rows = [{ ...row, reason: 'Later' }]; return ok(run); }
      throw Error(method + ' ' + path);
    });
    assert.equal(fixture.router.currentRoute.value.matched.at(-1)?.path, '/paused-flows');
    const { root } = await fixture.mount('/src/flows/PausedFlows.vue'); await settle();
    const date = new Intl.DateTimeFormat('de-DE', { timeZone: 'America/New_York', dateStyle: 'medium', timeStyle: 'short' });
    for (const text of [row.flowLabel, row.reason, date.format(new Date(row.updatedAt)), date.format(new Date(row.expiresAt))]) {
      assert.ok(value(root).includes(text), text);
    }
    await findButton(root, 'Resume')!.props.onClick(); await settle();
    assert.equal(fixture.router.currentRoute.value.path, '/flow-run/run%2F1');
    assert.deepEqual(fixture.modals.layers.value, { page: '/paused-flows' });
    await t.test('operate the run window', async scope => {
      const window = await fixture.mount('/src/flows/FlowRun.vue', {}, scope); await settle();
      assert.deepEqual(fixture.calls, ['GET ' + list, 'GET ' + runPath, ...(action === 'close' ? [] : ['POST ' + runPath + '/resume'])]);
      const dialog = window.root.find('dialog').find(el => el.open)!;
      if (action === 'finish') await findButton(dialog, 'Finish')!.props.onClick();
      else {
        if (action === 'pause') {
          findButton(dialog, 'Pause')!.props.onClick(); await settle();
          const confirm = window.root.find('dialog').find(el => el !== dialog && el.open)!;
          await findButton(confirm, 'Pause')!.props.onClick(); await settle();
          assert.ok(value(root).includes('Later'));
        } else rows = [{ ...row, reason: 'Still open' }];
        await dialog.find('button').find(el => el.props['aria-label'] === messages['action.close'])!.props.onClick();
      }
      await settle();
      assert.equal(fixture.router.currentRoute.value.path, '/paused-flows');
    });
    assert.equal(fixture.calls.at(-1), 'GET ' + list);
    assert.equal(root.find('tbody').flatMap(el => el.find('tr')).length, rows.length);
    if (rows.length) assert.ok(value(root).includes(rows[0].reason));
  });
}

for (const status of [204, 404]) {
  test('unavailable flow stays listed until confirmed delete returns ' + status, async t => {
    let removed = false;
    const { mount, router, calls } = await setup(t, '/paused-flows', (path, method) => {
      if (path === list) return ok({ runs: removed ? [] : [row] });
      if (method === 'DELETE') { removed = true; return status === 404 ? denied('NOT_FOUND', 404) : new Response(null, { status }); }
      if (path.endsWith('/resume')) return denied('FLOW_UNAVAILABLE', 409);
      return ok(run);
    });
    const { root, focused } = await mount('/src/flows/PausedFlows.vue'); await settle();
    await findButton(root, 'Resume')!.props.onClick(); await settle();
    assert.equal(router.currentRoute.value.path, '/paused-flows');
    assert.ok(value(root).includes(messages['screenFlow.FLOW_UNAVAILABLE']));
    assert.ok(value(root).includes(row.flowLabel));
    const resume = findButton(root, 'Resume'); assert.ok(!resume || resume.disabled);
    const remove = findButton(root.find('tbody')[0], 'Delete')!;
    remove.props.onClick(); await settle();
    const confirm = root.find('dialog').find(el => el.open)!;
    assert.equal(focused(), findButton(confirm, 'Cancel'));
    findButton(confirm, 'Cancel')!.props.onClick(); await settle(); assert.equal(removed, false);
    remove.props.onClick(); await settle();
    await findButton(confirm, 'Delete')!.props.onClick(); await settle();
    assert.deepEqual(calls.slice(-2), ['DELETE ' + saved + '/run%2F1', 'GET ' + list]);
    assert.equal(confirm.open, false); assert.equal(root.find('tbody').length, 0);
    assert.equal(root.findAll(el => el.props.role === 'alert').length, 0);
  });
}

test('closing a record flow fetches the record and its menu again', async t => {
  const id = '123456789012345', object = 'ContentDocument';
  const record = 'sobjects/' + object + '/' + id;
  const detail = '/r/' + object + '/' + id;
  let name = 'Before', rows = [row];
  const { mount, router, calls, modals } = await setup(t, '/o/' + object, path => {
    if (path === record) return ok({ Name: name });
    if (path.endsWith('/describe')) return ok({ name: object, fields: [{ name: 'Name', nameField: true }] });
    if (path.endsWith('/layouts')) return ok({ layouts: [] });
    if (path === base) return ok({ flows: [{ name: 'Visit', label: 'Visit' }] });
    if (path === list) return ok({ runs: rows });
    return ok({ records: [], storedFields: [], rollups: [] });
  });
  await router.push(detail);
  const { root } = await mount('/src/records/RecordPage.vue', { id, object }); await settle();
  const header = root.find('header')[0];
  assert.equal(value(header.find('h2')[0]), 'Before');
  findButton(header, 'Run flow')!.props.onClick(); await nextTick();
  await router.push(header.find('a').find(el => value(el) === 'Visit')!.props.href);
  await router.replace('/flow-run/started');
  assert.deepEqual(modals.layers.value, { page: '/o/' + object, detail });
  name = 'After'; rows = [];
  await modals.useRouteModal().close(); await settle();
  assert.equal(router.currentRoute.value.fullPath, detail);
  assert.equal(value(header.find('h2')[0]), 'After');
  assert.equal(calls.filter(call => call === 'GET ' + record).length, 2);
  findButton(header, 'Run flow')!.props.onClick(); await nextTick();
  assert.ok(!header.find('a').some(el => el.props.href === '/paused-flows'));
});

test('a refused paused-run delete stays in its confirmation and explains the retry time', async t => {
  const { mount } = await setup(t, '/paused-flows', (path, method) => {
    if (path === list) return ok({ runs: [row] });
    assert.equal(method, 'DELETE');
    return new Response(null, { status: 429, headers: { 'Retry-After': '42' } });
  });
  const { root } = await mount('/src/flows/PausedFlows.vue'); await settle();
  findButton(root.find('tbody')[0], 'Delete')!.props.onClick(); await settle();
  const dialog = root.find('dialog').find(el => el.open)!;
  await findButton(dialog, 'Delete')!.props.onClick(); await settle();
  assert.equal(dialog.open, true);
  assert.match(value(dialog.findAll(el => el.props.role === 'alert')[0]), /42/);
  assert.ok(value(root.find('tbody')[0]).includes(row.flowLabel));
});
