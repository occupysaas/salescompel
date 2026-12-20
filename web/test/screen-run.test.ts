import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createSSRApp, h, nextTick } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { mountSfc, startServer } from './support/sfc-renderer.ts';
import { appRoutes } from '../src/app/routes.ts';
import { fallbackLayers } from '../src/app/modal-layers.ts';
import { bootstrap, signOut } from '../src/session.ts';
import { ScreenRunState } from '../src/flows/screen-run-state.ts';

const field = { valueLabel: '', scale: 0, maxLength: 0, choices: null, content: null, visible: null, help: '', name: 'Text', label: 'Your text', type: 'text', required: true, value: 'initial' };
const screen = { name: 'First', back: true, pause: true, last: false, fields: [
  field, { ...field, name: 'Hidden', visible: { logic: 'and', conditions: [{ result: false }] } },
  { ...field, name: 'Display', type: 'displayText' }, { ...field, name: 'Many', type: 'multiselect', value: ['one'] },
] };
const run = { id: 'id1', revision: 2, status: 'running', flowLabel: 'Visit', changed: false, resumed: false, recordId: '', screen, pausedText: null };
const ok = (value: unknown = run) => Response.json(value);
const refused = (code: string, status: number) => Response.json([{ errorCode: code }], { status });

async function setup(t: import('node:test').TestContext, ...responses: (() => Response | Promise<Response>)[]) {
  const calls: { path: string; method: string; wire: string; body: any }[] = [];
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    if (url.endsWith('/session/token')) return ok({ accessToken: 'mock', expiresIn: 300, user: {} });
    if (url.endsWith('/session/logout')) return new Response(null, { status: 204 });
    calls.push({ path: url, method: init.method, wire: init.body, body: init.body && JSON.parse(init.body) });
    assert.ok(responses.length, 'unexpected request to ' + url);
    return responses.shift()!();
  });
  await bootstrap(); t.after(signOut);
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  await router.push('/flow/Visit?recordId=R');
  const state = new ScreenRunState(r => router.replace('/flow-run/' + r.id));
  return { state, calls, router };
}

test('screen run replaces the start address, submits only visible inputs and keeps choice IDs', async t => {
  const { state, calls, router } = await setup(t, ok, () => ok({ ...run, status: 'finished', screen: null }));
  for (const path of ['/flow/Visit', '/flow-run/id1']) {
    assert.deepEqual(router.resolve(path).meta, { modal: 'standard', kind: 'form' });
    assert.deepEqual(fallbackLayers(router.resolve(path)), { page: '/' });
  }
  await state.start('Visit', { recordId: 'R' });
  assert.equal(router.currentRoute.value.path, '/flow-run/id1');
  assert.deepEqual(calls[0].body.inputs, { recordId: 'R' });
  state.answers.Text = '';
  await state.next();
  assert.ok(calls[1].path.endsWith('/screenFlows/-/runs/id1/next'));
  assert.deepEqual(calls[1].body, { revision: 2, answers: { Text: null, Many: ['one'] } });
  assert.equal(state.run.status, 'finished');
});

test('screen run binds every field error, clears errors on submit and replaces stale screens including paused', async t => {
  const invalid = { code: 'RULE', field: 'Text', message: 'Please pick another.' };
  const { state } = await setup(t, ok, () => Response.json({ errorCode: 'INVALID_ANSWERS', fields: [invalid] }, { status: 400 }),
    () => Response.json({ errorCode: 'STALE_REVISION', run: { ...run, revision: 3 } }, { status: 409 }),
    () => Response.json({ errorCode: 'STALE_REVISION', run: { ...run, status: 'paused', screen: null } }, { status: 409 }));
  await state.open('id1'); await state.next();
  assert.deepEqual(state.errors.Text, invalid);
  const saving = state.next(); assert.deepEqual(Object.keys(state.errors), []); await saving;
  assert.equal(state.run.revision, 3); assert.equal(state.error, 'STALE_REVISION');
  await state.previous(); assert.equal(state.run.status, 'paused'); assert.equal(state.run.screen, null);
});

test('screen run retries the same start and step, blocks duplicate clicks and stops on a lost final reply', async t => {
  const offline = () => { throw new TypeError('offline'); };
  let reply!: (r: Response) => void;
  const { state, calls } = await setup(t, offline, () => new Promise(done => { reply = done; }), offline, () => refused('NOT_FOUND', 404));
  await state.start('Visit', {});
  const retry = state.retry(); assert.equal(state.busy, true);
  await state.start('Visit', {}); await new Promise(done => setImmediate(done)); reply(ok()); await retry;
  assert.ok(calls[0].body.requestId); assert.deepEqual(calls[0], calls[1]);
  state.answers.Text = 'draft'; await state.next();
  assert.equal(state.answers.Text, 'draft'); assert.equal(state.run.screen.name, 'First');
  await state.retry(); assert.deepEqual(calls[2], calls[3]);
  assert.equal(state.error, 'RUN_GONE'); assert.equal(state.run, null); assert.equal(state.canRetry, false);
});

test('screen run close confirms running runs, mentions saved changes, and deletes only after confirmation', async t => {
  const { state, calls } = await setup(t, ok, () => ok({ ...run, changed: true, revision: 3 }), () => new Response(null, { status: 204 }));
  await state.open('id1'); assert.equal(state.closePrompt, 'discard');
  await state.next(); assert.equal(state.closePrompt, 'changed');
  await state.discard(); assert.equal(calls[2].method, 'DELETE'); assert.equal(state.closePrompt, null);
});

test('opening a resumed run by address keeps it saved on close', async t => {
  const { state, calls } = await setup(t, () => ok({ ...run, resumed: true }));
  await state.open('id1');
  assert.equal(state.closePrompt, null);
  state.answers.Text = 'draft';
  assert.equal(state.closePrompt, 'resumed');
  await state.discard();
  assert.deepEqual(calls.map(call => call.method), ['GET']);
});

test('resuming an already running saved run needs only the open request', async t => {
  const { state, calls } = await setup(t, () => ok({ ...run, resumed: true }));
  await state.resume('id1');
  assert.equal(state.closePrompt, null);
  assert.equal(calls.length, 1);
});

test('screen run resume asks only for unsaved edits and leaves the saved run intact', async t => {
  const { state, calls } = await setup(t, () => ok({ ...run, status: 'paused', screen: null }), () => ok({ ...run, resumed: true }));
  await state.resume('id1');
  assert.deepEqual(calls[1].body, { revision: 2 }); assert.equal(state.closePrompt, null);
  state.answers.Text = 'edit'; assert.equal(state.closePrompt, 'resumed');
  state.answers.Text = 'initial'; assert.equal(state.closePrompt, null);
  await state.discard(); assert.equal(calls.length, 2);
});

test('screen run terminal starts and paused runs close without confirming', async t => {
  const terminal = (status: string) => () => ok({ ...run, status, screen: null });
  const { state } = await setup(t, terminal('failed'), terminal('finished'), terminal('paused'));
  for (const status of ['failed', 'finished', 'paused']) {
    await state.start('Visit', {}); assert.equal(state.run.status, status);
    assert.equal(state.run.screen, null); assert.equal(state.closePrompt, null);
  }
});

test('screen run rich text escapes typed markup and isolates external links', async t => {
  const server = await startServer(t);
  const { default: RichText } = await server.ssrLoadModule('/src/flows/RichText.vue');
  const html = await renderToString(createSSRApp(() => h(RichText, { nodes: [
    { tag: 'p', children: [{ text: '<img onerror>' }] }, { tag: 'a', href: 'https://example.org', children: [{ text: 'A' }] },
  ] })));
  assert.match(html, /&lt;img onerror&gt;/); assert.match(html, /target="_blank"/); assert.match(html, /rel="noopener noreferrer"/);
});

test('screen run error codes have messages in all five languages', () => {
  for (const locale of ['en_US', 'de', 'fr', 'iw', 'pt_BR']) {
    const messages = JSON.parse(readFileSync(new URL('../../locales/messages/' + locale + '.json', import.meta.url), 'utf8'));
    for (const code of ['REQUIRED', 'BAD_EMAIL', 'BAD_URL', 'BAD_CHOICE', 'BAD_VALUE', 'NO_RECORD', 'TOO_LONG', 'RULE',
      'STALE_REVISION', 'FLOW_UNAVAILABLE', 'INVALID_ANSWERS', 'RUN_GONE']) assert.ok(messages['screenFlow.' + code], locale + ' ' + code);
  }
});

test('mounted screen window focuses the first field, flags blur errors and disables actions until the server answers', async t => {
  const { mountSfc } = await import('./support/sfc-renderer.ts');
  const { nextTick, computed } = await import('vue');
  const { matchedRouteKey } = await import('vue-router');
  const settle = async () => { await new Promise(done => setImmediate(done)); await nextTick(); };
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const history = { state: {}, replaceState(state: object) { this.state = state; } };
  installRouteModals(router, { history });
  await router.push('/o/Account'); await router.push('/flow/Visit?q=hello');
  const calls: string[] = [];
  const received = { ...run, screen: { ...screen, fields: [field, { ...field, type: 'email', name: 'Email', value: '' }] } };
  let reply!: (r: Response) => void;
  t.mock.method(globalThis, 'fetch', async (url: string) => {
    if (url.endsWith('/session/token')) return ok({ accessToken: 'mock', expiresIn: 300, user: {} });
    calls.push(url);
    if (url.endsWith('/Visit/runs')) return ok(received);
    if (url.endsWith('/next')) return new Promise(done => { reply = done; });
    throw Error('unexpected request: ' + url);
  });
  await session.bootstrap();
  const { root, focused } = await mountSfc('/src/flows/FlowRun.vue', {}, t, server, app => {
    app.use(router); app.provide(matchedRouteKey, computed(() => router.currentRoute.value.matched.at(-1)!));
  });
  await settle();
  assert.equal(router.currentRoute.value.path, '/flow-run/id1');
  assert.equal(calls.length, 1);
  const dialog = root.find('dialog')[0];
  const [first, email] = dialog.find('input');
  assert.equal(focused(), first);
  const clickNamed = (node: typeof root, key: string) => node.find('button').find(b => b.text === key)!.props.onClick();
  const x = dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  x.props.onClick(); await settle();
  const confirm = root.find('dialog').find(d => d !== dialog && d.open)!;
  assert.equal(focused()?.props['data-keep'], '');
  clickNamed(confirm, 'form.keepEditing'); await settle();
  assert.equal(confirm.open, false); assert.equal(router.currentRoute.value.path, '/flow-run/id1');
  clickNamed(dialog, 'screenFlow.pause'); await settle();
  const pause = root.find('dialog').find(d => d !== dialog && d.open)!;
  assert.equal(pause.find('textarea')[0].props.maxlength, '255');
  clickNamed(pause, 'action.cancel'); await settle(); assert.equal(pause.open, false);
  const blur = () => email.closest('div')!.props.onFocusout({ currentTarget: { contains() { return false; } }, relatedTarget: null });
  blur(); await nextTick();
  assert.equal(email.props['aria-invalid'], true);
  const issue = () => dialog.find('p').find(p => p.props.id === email.props['aria-describedby']);
  assert.equal(issue()!.find('bdi')[0].text, 'screenFlow.REQUIRED');
  email.props.onInput({ target: { value: 'bad' } }); await nextTick(); blur(); await nextTick();
  assert.equal(issue()!.find('bdi')[0].text, 'screenFlow.BAD_EMAIL');
  const next = dialog.find('button').find(b => b.text === 'recordType.next')!;
  const saving = next.props.onClick(); await settle();
  assert.ok(dialog.find('button').every(b => b.disabled));
  reply(Response.json({ errorCode: 'INVALID_ANSWERS', fields: [{ field: 'Email', code: 'RULE', message: '<review>' }] }, { status: 400 }));
  await saving; await settle();
  assert.equal(focused(), email); assert.equal(issue()!.find('bdi')[0].text, '<review>');
  const finish = next.props.onClick(); await settle();
  reply(ok({ ...run, status: 'finished', screen: null })); await finish; await settle();
  assert.equal(router.currentRoute.value.path, '/o/Account');
});

test('a resumed run stays saved after a lost Resume reply and a stale retry', async t => {
  const { state, calls } = await setup(t, () => ok({ ...run, status: 'paused', screen: null }),
    () => { throw new TypeError('offline'); },
    () => Response.json({ errorCode: 'STALE_REVISION', run: { ...run, resumed: true } }, { status: 409 }));
  await state.resume('id1'); await state.retry();
  assert.equal(state.closePrompt, null);
  state.answers.Text = 'draft'; assert.equal(state.closePrompt, 'resumed');
  await state.discard(); assert.equal(calls.length, 3);
});

test('screen window evaluates visibility against the blank values it submits', async t => {
  const other = { ...field, name: 'WhenBlank', visible: { logic: 'and', conditions: [{ field: 'Text', operator: 'IsNull', value: true }] } };
  const { state, calls } = await setup(t, () => ok({ ...run, screen: { ...screen, fields: [field, other] } }), ok);
  await state.open('id1');
  state.answers.Text = '   ';
  assert.ok(state.visible.has('WhenBlank'));
  await state.next(); assert.deepEqual(calls[1].body.answers, { Text: null, WhenBlank: 'initial' });
});

test('screen run submits exact numeric answers while preserving literal text for server validation', async t => {
  const number = { ...field, type: 'number', name: 'Amount', scale: 2, value: null };
  const { state, calls } = await setup(t, () => ok({ ...run, screen: { ...screen, fields: [number, field] } }), ok);
  await state.open('id1');
  const { RawNumber } = await import('../src/records/fields.ts');
  state.answers.Amount = new RawNumber('9007199254740993.01');
  state.answers.Text = '\0raw0\0';
  await state.pause('later');
  assert.ok(calls[1].wire.includes('"Amount":9007199254740993.01'));
  assert.equal(calls[1].body.answers.Text, '\0raw0\0');
  assert.equal(calls[1].body.reason, 'later');
});

test('screen field controls match every supported type and describe their labels, help and errors', async t => {
  const server = await startServer(t);
  const { default: Field } = await server.ssrLoadModule('/src/flows/ScreenField.vue');
  const controls: Record<string, RegExp> = {
    text: /type="text"/, number: /inputmode="decimal"/, currency: /inputmode="decimal"/,
    checkbox: /type="checkbox"/, toggle: /role="switch"/, date: /type="date"/, datetime: /type="datetime-local"/,
    email: /type="email"/, url: /type="url"/, phone: /type="tel"/, longText: /<textarea[^>]*maxlength="131072"/,
    radio: /<fieldset[^>]*>.*<legend[^>]*>.*type="radio"/s, checkboxGroup: /<fieldset[^>]*>.*<legend[^>]*>.*type="checkbox"/s,
    dropdown: /<select[^>]*>/, multiselect: /<select[^>]*multiple/, lookup: /type="search"/, displayText: /<bdi[^>]*>Shown text<\/bdi>/,
  };
  for (const [type, expected] of Object.entries(controls)) {
    const html = await renderToString(createSSRApp(() => h(Field, {
      field: { ...field, type, help: 'Help', choices: [{ id: 'one', label: 'אחד' }], content: [{ text: 'Shown text' }] },
      modelValue: type === 'multiselect' ? ['one'] : null, runId: 'id1', disabled: false,
      error: { field: 'Text', code: 'RULE', message: 'Check answer' },
    })));
    assert.match(html, expected, type);
    if (type === 'displayText') continue;
    const ids = /aria-describedby="([^"]+)"/.exec(html)![1].split(' ');
    assert.equal(ids.length, 2);
    for (const id of ids) assert.ok(html.includes('id="' + id + '"'), type + ' ' + id);
    assert.match(html, /<bdi[^>]*>Your text<\/bdi>/);
  }
  const { blurCode } = await import('../src/flows/screen-run-state.ts');
  for (const [value, code] of [['', 'REQUIRED'], ['file:///tmp/no', 'BAD_URL'], ['https://', 'BAD_URL'], ['https://example.org', '']]) {
    assert.equal(blurCode({ ...field, type: 'url' } as never, value), code);
  }
});

async function mountLookup(t: import('node:test').TestContext) {
  const server = await startServer(t);
  const { screenFlowsApi } = await server.ssrLoadModule('/src/flows/screen-flows-api.ts');
  const answers: (string | null)[] = [];
  const { root, app } = await mountSfc('/src/flows/ScreenLookup.vue', {
    runId: run.id, field: 'Look', initialLabel: 'Saved record', modelValue: 'saved-id', disabled: false,
    'onUpdate:modelValue': (answer: string | null) => answers.push(answer),
  }, t, server);
  const lookup = t.mock.method(screenFlowsApi, 'lookup', async () => [{ id: 'chosen-id', name: 'Chosen' }]);
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const input = (value: string) => root.find('input')[0].props.onInput({ target: { value } });
  return { answers, input, lookup, root, app };
}

test('lookup submits unselected text literally and only clears a blank answer', async t => {
  const { answers, input } = await mountLookup(t);
  input('  typed name ');
  input('  ');
  assert.deepEqual(answers, ['  typed name ', null]);
});

test('lookup waits for the last keystroke, retries immediately and chooses the record ID', async t => {
  const { answers, input, lookup, root } = await mountLookup(t);
  lookup.mock.mockImplementationOnce(async () => { throw new TypeError('offline'); });
  input('Al');
  t.mock.timers.tick(200);
  input('Alice');
  t.mock.timers.tick(249);
  assert.equal(lookup.mock.callCount(), 0);
  t.mock.timers.tick(1);
  assert.equal(lookup.mock.calls[0].arguments[2], 'Alice');
  await new Promise(done => setImmediate(done));
  await root.find('button').find(b => b.text === 'app.retry')!.props.onClick();
  await nextTick();
  assert.equal(lookup.mock.callCount(), 2);
  const choose = root.find('li')[0].find('button')[0];
  input('new draft');
  choose.props.onClick();
  await nextTick();
  assert.equal(root.find('input')[0].props.value, 'Chosen');
  assert.equal(answers.at(-1), 'chosen-id');
  t.mock.timers.tick(250);
  assert.equal(lookup.mock.callCount(), 2);
});

test('lookup cancels a pending search when cleared or unmounted', async t => {
  const { input, lookup, app } = await mountLookup(t);
  input('Al');
  input('   ');
  t.mock.timers.tick(250);
  assert.equal(lookup.mock.callCount(), 0);
  input('Elsa');
  app.unmount();
  t.mock.timers.tick(250);
  assert.equal(lookup.mock.callCount(), 0);
});
