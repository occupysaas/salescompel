import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import * as session from '../src/session.ts';
import { api, ApiError } from '../src/api.ts';
const user = { id: 'u1', name: 'User', username: 'user', language: 'iw', locale: 'he_IL', timeZone: 'Asia/Jerusalem' };
const originalFetch = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await session.signOut(); globalThis.fetch = originalFetch; });
function token(value = 'secret') { return Response.json({ accessToken: value, expiresIn: 120, user }); }
test('bootstrap uses the same-origin session contract and a 401 ends the session', async () => {
  const reasons: string[] = [];
  const off = session.onSessionEnded(reason => reasons.push(reason));
  globalThis.fetch = async (path, init) => {
    assert.equal(path, '/candidate/session/token'); assert.equal(init?.method, 'POST');
    assert.equal(init?.credentials, 'same-origin'); assert.equal(new Headers(init?.headers).get('X-SalesCompel-Session'), '1');
    return Response.json({ error: 'no_session' }, { status: 401 });
  };
  assert.equal(await session.bootstrap(), null);
  assert.deepEqual(reasons, ['expired']); off();
});
test('bootstrap deduplicates and accessToken refreshes 60 seconds before expiry', async () => {
  const now = Date.now; let clock = 100000; Date.now = () => clock;
  let calls = 0; globalThis.fetch = async () => token(`secret${++calls}`);
  try {
    assert.deepEqual(await Promise.all([session.bootstrap(), session.bootstrap()]), [user, user]);
    assert.equal(await session.accessToken(), 'secret1'); clock += 61000;
    assert.deepEqual(await Promise.all([session.accessToken(), session.accessToken()]), ['secret2', 'secret2']); assert.equal(calls, 2);
  } finally { Date.now = now; }
});
test('signOut clears the token even if logout fails', async () => {
  globalThis.fetch = async () => token(); await session.bootstrap();
  const reasons: string[] = []; const off = session.onSessionEnded(r => reasons.push(r));
  globalThis.fetch = async () => { throw new Error('offline'); };
  await assert.rejects(session.signOut());
  await assert.rejects(session.accessToken()); assert.deepEqual(reasons, ['signedOut']); off();
});
test('API retries one 401 with a fresh token and preserves structured field errors', async () => {
  let tokens = 0; let requests = 0;
  globalThis.fetch = async (path, init) => {
    if (path === '/candidate/session/token') return token(`secret${++tokens}`);
    requests++;
    assert.equal(new Headers(init?.headers).get('Authorization'), `Bearer secret${requests}`);
    return requests === 1 ? new Response(null, { status: 401 }) : Response.json([{ errorCode: 'INVALID_FIELD', fields: ['Name'], message: 'private detail' }], { status: 400 });
  };
  await session.bootstrap();
  await assert.rejects(api('sobjects'), (error: unknown) => error instanceof ApiError && error.status === 400 && error.code === 'INVALID_FIELD' && error.fields[0] === 'Name' && !error.message.includes('private detail'));
  assert.equal(tokens, 2); assert.equal(requests, 2);
});
test('a second API 401 ends the session without a retry loop', async () => {
  let requests = 0; globalThis.fetch = async path => path === '/candidate/session/token' ? token() : (requests++, new Response(null, { status: 401 }));
  await session.bootstrap(); const reasons: string[] = []; const off = session.onSessionEnded(r => reasons.push(r));
  await assert.rejects(api('sobjects'), (e: unknown) => e instanceof ApiError && e.status === 401);
  assert.equal(requests, 2); assert.deepEqual(reasons, ['expired']); off();
});
test('logout uses the required header and notifies subscribers after clearing memory', async () => {
  globalThis.fetch = async () => token(); await session.bootstrap();
  let ended: Promise<unknown> | undefined;
  const off = session.onSessionEnded(reason => { if (reason === 'signedOut') ended = assert.rejects(session.accessToken()); });
  globalThis.fetch = async (path, init) => {
    assert.equal(path, '/candidate/session/logout'); assert.equal(init?.method, 'POST');
    assert.equal(init?.credentials, 'same-origin'); assert.equal(new Headers(init?.headers).get('X-SalesCompel-Session'), '1');
    return new Response(null, { status: 204 });
  };
  await session.signOut(); await ended; off();
});
test('an in-flight refresh cannot restore a token after sign-out', async () => {
  let finish: (response: Response) => void = () => {};
  globalThis.fetch = async path => path === '/candidate/session/token' ? new Promise<Response>(resolve => { finish = resolve; }) : new Response(null, { status: 204 });
  const loading = session.bootstrap(); await session.signOut(); finish(token());
  assert.equal(await loading, null); await assert.rejects(session.accessToken());
});
test('concurrent API 401s share a refresh', async () => {
  let tokens = 0; let requests = 0;
  globalThis.fetch = async (path, init) => {
    if (path === '/candidate/session/token') return token(`secret${++tokens}`);
    requests++;
    return new Headers(init?.headers).get('Authorization') === 'Bearer secret1' ? new Response(null, { status: 401 }) : Response.json({ ok: true });
  };
  await session.bootstrap();
  assert.deepEqual(await Promise.all([api('sobjects'), api('sobjects')]), [{ ok: true }, { ok: true }]);
  assert.equal(tokens, 2); assert.equal(requests, 4);
});
test('scheduled refresh renews a quiet session before token expiry', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 100000 });
  let calls = 0; globalThis.fetch = async () => token(`secret${++calls}`);
  await session.bootstrap(); t.mock.timers.tick(60000);
  assert.equal(await session.accessToken(), 'secret2'); assert.equal(calls, 2);
});
test('signIn sends an encoded hash route by browser navigation', () => {
  const originalWindow = globalThis.window;
  let location = '';
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { location: { assign: (value: string) => { location = value; } } } });
  try {
    session.signIn('#/o/Thing__c/new?parent=P:001');
    assert.equal(location, '/candidate/session/start?return=%23%2Fo%2FThing__c%2Fnew%3Fparent%3DP%3A001');
  } finally { Object.defineProperty(globalThis, 'window', { configurable: true, value: originalWindow }); }
});
for (const failure of ['network', '503']) test(`transient ${failure} retains valid token, backs off and never ends session`, async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 100000 });
  globalThis.fetch = async () => token(); await session.bootstrap();
  const reasons: string[] = []; const off = session.onSessionEnded(r => reasons.push(r));
  let calls = 0;
  globalThis.fetch = async () => { calls++; if (failure === 'network') throw new Error('offline'); return new Response(null, { status: 503 }); };
  try {
    t.mock.timers.tick(61000);
    assert.equal(await session.accessToken(), 'secret'); assert.equal(calls, 1);
    assert.equal(await session.accessToken(), 'secret'); assert.equal(calls, 1);
    t.mock.timers.tick(5000); assert.equal(await session.accessToken(), 'secret'); assert.equal(calls, 2);
    t.mock.timers.tick(15000); assert.equal(await session.accessToken(), 'secret'); assert.equal(calls, 3);
    t.mock.timers.tick(40000); await assert.rejects(session.accessToken(), /offline|503/);
    assert.deepEqual(reasons, []);
    globalThis.fetch = async () => token('recovered');
    t.mock.timers.tick(20000); assert.equal(await session.accessToken(), 'recovered');
  } finally { off(); }
});
test('logout blocks bootstrap and token access throughout the logout POST', async () => {
  globalThis.fetch = async () => token(); await session.bootstrap();
  let finish!: (response: Response) => void;
  let tokenCalls = 0;
  globalThis.fetch = async path => {
    if (path === '/candidate/session/logout') return new Promise(resolve => { finish = resolve; });
    tokenCalls++; return token();
  };
  const off = session.onSessionEnded(() => { void session.bootstrap(); });
  const logout = session.signOut();
  assert.equal(await session.bootstrap(), null); await assert.rejects(session.accessToken());
  assert.equal(tokenCalls, 0); finish(new Response(null, { status: 204 })); await logout; off();
});
test('overlapping logouts keep bootstrap blocked until every logout finishes', async () => {
  globalThis.fetch = async () => token(); await session.bootstrap();
  const finishes: ((response: Response) => void)[] = [];
  globalThis.fetch = async path => path === '/candidate/session/logout' ? new Promise(resolve => finishes.push(resolve)) : token();
  const first = session.signOut(); const second = session.signOut();
  finishes[0]!(new Response(null, { status: 204 })); await first;
  try { assert.equal(await session.bootstrap(), null); }
  finally { finishes[1]!(new Response(null, { status: 204 })); await second; }
});
for (const failure of ['network', '503']) test(`first bootstrap rejects ${failure} without signing out or creating a hidden session`, async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 100000 });
  let calls = 0; const reasons: string[] = [];
  const off = session.onSessionEnded(reason => reasons.push(reason));
  globalThis.fetch = async () => { calls++; if (failure === 'network') throw new Error('offline'); return new Response(null, { status: 503 }); };
  try {
    await assert.rejects(session.bootstrap(), /offline|503/);
    await assert.rejects(session.accessToken(), /offline|503/);
    globalThis.fetch = async () => { calls++; return token('retry'); };
    t.mock.timers.tick(120000); await new Promise(resolve => setImmediate(resolve));
    assert.equal(calls, 1); assert.deepEqual(reasons, []);
    assert.deepEqual(await session.bootstrap(), user); assert.equal(await session.accessToken(), 'retry');
  } finally { off(); }
});

test('an invalid session zone formats dates in the browser zone', async () => {
  globalThis.fetch = async () => Response.json({ accessToken: 'mock', expiresIn: 120, user: { ...user, timeZone: 'Invalid/Zone' } });
  await session.bootstrap();
  const date = new Date('2026-12-11T23:30:00Z');
  assert.equal(session.sessionDateFormat('sv-SE').format(date), new Intl.DateTimeFormat('sv-SE').format(date));
});
