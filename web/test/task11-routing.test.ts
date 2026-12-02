import test from 'node:test';
import assert from 'node:assert/strict';
import { createRouter, createMemoryHistory } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { createSessionGuard } from '../src/app/route-guard.ts';
import { sessionEndedRedirect } from '../src/app/routing.ts';
import { endSession, onSessionEnded } from '../src/session.ts';

test('a failed logout retry preserves the original return route', () => {
  const current = { path: '/signed-out', fullPath: '/signed-out?return=...', query: { return: '#/r/Thing__c/001?x=1' }, matched: [{}] };
  assert.deepEqual(sessionEndedRedirect(current, 'signedOut', true), {
    path: '/signed-out', query: { return: '#/r/Thing__c/001?x=1', reason: 'signedOut', logoutError: '1' },
  });
});
test('guard-time session expiry preserves the requested page instead of the previous page', async () => {
  let expired = false;
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const guard = createSessionGuard({ bootstrap: async () => {
    if (expired) { endSession(); await new Promise(resolve => setImmediate(resolve)); return null; }
    return { id: 'u', name: '', username: '', language: 'en_US', locale: '', timeZone: '' };
  }, loadObjects: async () => [{ name: 'Thing__c', queryable: true }], applyLanguage: async () => {} });
  router.beforeEach(guard.beforeEach);
  const redirects: unknown[] = [];
  let competing: Promise<unknown> | undefined;
  const stop = onSessionEnded(reason => {
    guard.reset();
    const redirect = guard.sessionEndedRedirect(router.currentRoute.value, reason);
    redirects.push(redirect);
    if (redirect) competing = router.replace(redirect);
  });
  try {
    await router.push('/o/Thing__c'); expired = true;
    await router.push('/r/Thing__c/001?x=1');
    await competing;
    assert.deepEqual(redirects, [null]);
    assert.equal(router.currentRoute.value.path, '/signed-out');
    assert.equal(router.currentRoute.value.query.return, '#/r/Thing__c/001?x=1');
  } finally { stop(); }
});
test('legacy preview routes redirect to live lists, records and forms with queries preserved', async () => {
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  for (const [old, target] of [
    ['/preview', '/'], ['/preview/accounts', '/o/Account'], ['/preview/contacts', '/o/Contact'],
    ['/preview/accounts/001', '/r/Account/001'], ['/preview/contacts/003/edit', '/r/Contact/003/edit'],
    ['/preview/accounts/new?parent=X:001', '/o/Account/new?parent=X:001'], ['/preview/evidence', '/'],
  ]) { await router.push(old!); assert.equal(router.currentRoute.value.fullPath, target); }
});

test('matched legacy routes do not suppress session end handling', () => {
  for (const path of ['/preview', '/preview/accounts']) {
    assert.equal(sessionEndedRedirect({ path, fullPath: path, query: {}, matched: [{}] }, 'expired')?.path, '/signed-out');
  }
});
