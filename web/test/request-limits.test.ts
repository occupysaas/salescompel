import { test, afterEach, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h, type Component } from 'vue';
import { renderToString } from 'vue/server-renderer';
import * as session from '../src/session.ts';
import { api, apiBlob, ApiError } from '../src/api.ts';
import { errorCode, limitCode, limitMessage } from '../src/records/errors.ts';
import { describe } from '../src/records/metadata.ts';
import { SearchState, searchObjects } from '../src/search/search-state.ts';
import { createSessionGuard } from '../src/app/route-guard.ts';
const user = { id: 'u1', name: 'User', username: 'user', language: 'en_US', locale: 'en_US', timeZone: 'UTC' };
const tokenPath = '/candidate/session/token';
const token = (value = 'secret') => Response.json({ accessToken: value, expiresIn: 120, user });
const refused = (wait: string) => Response.json([{ errorCode: 'REQUEST_LIMIT_EXCEEDED', message: 'server text' }], { status: 429, headers: { 'Retry-After': wait } });
const originalFetch = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await session.signOut(); globalThis.fetch = originalFetch; });
const settle = async () => { for (let i = 0; i < 5; i++) await new Promise(resolve => setImmediate(resolve)); };
function clock(t: TestContext) { t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 100000 }); }
/** Counts how often the session ended. */
function ends(t: TestContext): string[] {
  const reasons: string[] = []; const off = session.onSessionEnded(r => reasons.push(r)); t.after(off);
  return reasons;
}

test('a throttled call carries the stated wait, is not sent again and keeps the session', async t => {
  let requests = 0;
  globalThis.fetch = async path => path === tokenPath ? token() : (requests++, refused('7'));
  await session.bootstrap(); const reasons = ends(t);
  for (const call of [() => api('query?q=x'), () => api('sobjects/Account', 'POST', {}), () => apiBlob('x')]) {
    await assert.rejects(call(), (e: unknown) => e instanceof ApiError && e.status === 429 && e.retryAfter === 7 && errorCode(e) === 'REQUEST_LIMIT_EXCEEDED:7');
  }
  assert.equal(requests, 3); assert.deepEqual(reasons, []); assert.equal(await session.accessToken(), 'secret');
});
test('a missing or unusable Retry-After counts as one second', async () => {
  globalThis.fetch = async path => path === tokenPath ? token() : refused('soon');
  await session.bootstrap();
  await assert.rejects(api('limits'), (e: unknown) => errorCode(e) === 'REQUEST_LIMIT_EXCEEDED:1');
});
test('the daily allowance has its own message and other codes stay codes', async () => {
  globalThis.fetch = async path => path === tokenPath ? token() : Response.json([{ errorCode: 'REQUEST_LIMIT_EXCEEDED', message: 'server text' }], { status: 403 });
  await session.bootstrap();
  await assert.rejects(api('limits'), (e: unknown) => { assert.deepEqual(limitMessage(errorCode(e)), { key: 'state.dailyLimit', values: {} }); return true; });
  assert.deepEqual(limitMessage('REQUEST_LIMIT_EXCEEDED:12'), { key: 'state.throttled', values: { seconds: 12 } });
  for (const code of ['', undefined, 'INVALID_FIELD', 'REQUEST_LIMIT_EXCEEDED:', 'REQUEST_LIMIT_EXCEEDED:0', 'REQUEST_LIMIT_EXCEEDED:1x']) assert.equal(limitMessage(code), undefined);
  assert.equal(limitCode(new Error('x')), undefined); assert.equal(errorCode(new ApiError(400, 'INVALID_FIELD')), 'INVALID_FIELD');
});
test('a throttled first sign-in waits as stated and asks once more', async t => {
  clock(t); let calls = 0;
  globalThis.fetch = async () => ++calls === 1 ? refused('4') : token();
  const first = session.bootstrap(); await settle();
  t.mock.timers.tick(3999); await settle(); assert.equal(calls, 1);
  t.mock.timers.tick(1); assert.deepEqual(await first, user); assert.equal(calls, 2);
});
test('a second refusal, or a wait over a minute, is reported and does not sign out', async t => {
  clock(t); let calls = 0; const reasons = ends(t);
  globalThis.fetch = async () => (calls++, refused('2'));
  const first = assert.rejects(session.bootstrap(), (e: unknown) => errorCode(e) === 'REQUEST_LIMIT_EXCEEDED:2');
  await settle(); t.mock.timers.tick(2000); await first; assert.equal(calls, 2);
  globalThis.fetch = async () => (calls++, refused('61'));
  await assert.rejects(session.bootstrap(), (e: unknown) => errorCode(e) === 'REQUEST_LIMIT_EXCEEDED:61');
  assert.equal(calls, 3); assert.deepEqual(reasons, []);
});
test('a throttled renewal does not hold up calls while the token is valid', async t => {
  clock(t); globalThis.fetch = async () => token(); await session.bootstrap();
  const reasons = ends(t); let calls = 0;
  globalThis.fetch = async () => ++calls === 1 ? refused('20') : token('renewed');
  t.mock.timers.tick(60000); await settle();
  assert.equal(await session.accessToken(), 'secret'); assert.equal(calls, 1);
  t.mock.timers.tick(19999); await settle(); assert.equal(calls, 1);
  t.mock.timers.tick(1); await settle(); assert.equal(await session.accessToken(), 'renewed');
  assert.equal(calls, 2); assert.deepEqual(reasons, []);
});
test('a rejected token waits for a throttled renewal', async t => {
  clock(t); let tokens = 0, requests = 0;
  globalThis.fetch = async path => path === tokenPath ? (++tokens === 2 ? refused('3') : token(`secret${tokens}`))
    : ++requests === 1 ? new Response(null, { status: 401 }) : Response.json({ ok: true });
  await session.bootstrap();
  const call = api('limits'); await settle(); t.mock.timers.tick(3000);
  assert.deepEqual(await call, { ok: true }); assert.equal(tokens, 3); assert.equal(requests, 2);
});
test('signing out during the wait drops the retry', async t => {
  clock(t); let calls = 0;
  globalThis.fetch = async path => path === tokenPath ? (calls++, refused('5')) : new Response(null, { status: 204 });
  const first = session.bootstrap(); await settle(); await session.signOut();
  t.mock.timers.tick(5000); assert.equal(await first, null); assert.equal(calls, 1);
});
test('metadata is read once more after a short wait, and not after a long one', async t => {
  clock(t); let calls = 0;
  globalThis.fetch = async path => path === tokenPath ? token() : ++calls === 1 ? refused('1') : Response.json({ name: 'Account', fields: [] });
  await session.bootstrap();
  const read = describe('Account'); await settle(); t.mock.timers.tick(1000);
  assert.equal((await read).name, 'Account'); assert.equal(calls, 2);
  globalThis.fetch = async () => (calls++, refused('11'));
  await assert.rejects(describe('Contact'), (e: unknown) => errorCode(e) === 'REQUEST_LIMIT_EXCEEDED:11'); assert.equal(calls, 3);
});
test('global search describes at most eight objects at once, in order', async () => {
  const names = Array.from({ length: 50 }, (_, i) => `Thing${i}__c`);
  let open = 0, most = 0;
  globalThis.fetch = async path => {
    if (path === tokenPath) return token();
    if (String(path).endsWith('/sobjects')) return Response.json({ sobjects: names.map(name => ({ name, labelPlural: name, searchable: true, queryable: true })) });
    most = Math.max(most, ++open); await new Promise(resolve => setImmediate(resolve)); open--;
    return Response.json(String(path).endsWith('/layouts') ? { layouts: [{ detailLayoutSections: [] }] } : { name: 'x', fields: [] });
  };
  await session.bootstrap();
  assert.deepEqual((await searchObjects()).map(o => o.name), names);
  assert.ok(most > 2 && most <= 16, String(most));
});
test('search and the unavailable page keep the refusal', async () => {
  const error = new ApiError(429, 'REQUEST_LIMIT_EXCEEDED'); error.retryAfter = 9;
  const state = new SearchState({ objects: async () => { throw error; }, request: async () => [] });
  await state.search('acme'); assert.equal(state.message, 'REQUEST_LIMIT_EXCEEDED:9');
  await state.focus(); state.cancel(); state.text = ''; await state.focus(); assert.equal(state.message, 'REQUEST_LIMIT_EXCEEDED:9');
  for (const fails of ['bootstrap', 'objects']) {
    const guard = createSessionGuard({ bootstrap: async () => { if (fails === 'bootstrap') throw error; return user; }, loadObjects: async () => { throw error; }, applyLanguage: async () => {} });
    const to = { path: '/o/Account', fullPath: '/o/Account', params: {}, query: {}, hash: '', name: 'list' };
    assert.deepEqual(await (guard.beforeEach as unknown as (to: unknown) => Promise<unknown>)(to), { path: '/unavailable', query: { return: '/o/Account', limit: 'REQUEST_LIMIT_EXCEEDED:9' }, replace: true });
  }
});
test('screens and dialogs show both refusals in words in every locale', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const load = async (path: string) => (await server.ssrLoadModule(path)).default as Component;
    const RequestError = await load('/src/app/RequestError.vue'), ErrorText = await load('/src/app/ErrorText.vue'), Modal = await load('/src/app/ModalShell.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const render = async (component: Component, props: Record<string, unknown>) => (await renderToString(createSSRApp({ render: () => h(component, props) }).use(i18n))).replace(/<!--.*?-->/g, '').replaceAll('&#39;', "'");
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      const throttled = messages['state.throttled'].replace('{seconds}', '12');
      for (const [limit, text] of [['REQUEST_LIMIT_EXCEEDED:12', throttled], ['REQUEST_LIMIT_EXCEEDED', messages['state.dailyLimit']]]) {
        for (const html of [await render(RequestError, { code: limit }), await render(RequestError, { code: limit, bare: true }), await render(ErrorText, { code: limit }),
          await render(Modal, { title: 'x', error: messages['state.error'], errorCode: limit }), await render(Modal, { title: 'x', error: limit })]) {
          assert.ok(html.includes(text), `${code}: ${html}`); assert.doesNotMatch(html, /REQUEST_LIMIT/); assert.ok(!html.includes(messages['state.error']));
        }
      }
      assert.equal(await render(RequestError, { code: 'INVALID_FIELD' }), `${messages['state.error']} <bdi dir="ltr">INVALID_FIELD</bdi>`);
      assert.equal(await render(RequestError, { code: 'Report text', bare: true }), '<bdi>Report text</bdi>');
    }
  } finally { await server.close(); }
});
test('no screen prints an error code next to the general message itself', async () => {
  const root = new URL('../src/', import.meta.url);
  for (const file of (await readdir(root, { recursive: true })).filter(f => f.endsWith('.vue') && !f.endsWith('RequestError.vue') && !f.endsWith('AddToCampaign.vue'))) {
    const source = await readFile(new URL(file, root), 'utf8');
    assert.doesNotMatch(source, /t\('state\.error'\) *\}\}|\{\{ *state\.(?:\w+E|e)rror *\}\}/, `${file}: use RequestError`);
  }
});
