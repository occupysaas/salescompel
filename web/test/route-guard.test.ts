import test from 'node:test';
import assert from 'node:assert/strict';
import { createRouter, createMemoryHistory } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { createSessionGuard, updatePage } from '../src/app/route-guard.ts';
const user = { id: 'u', name: 'User', username: 'user', language: 'iw', locale: 'he_IL', timeZone: 'Asia/Jerusalem' };
const objects = [{ name: 'Thing__c', queryable: true }];
function setup(bootstrap = async () => user as typeof user | null) {
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const languages: string[] = [];
  const guard = createSessionGuard({ bootstrap, loadObjects: async () => objects, applyLanguage: async u => { languages.push(u.language); } });
  router.beforeEach(guard.beforeEach);
  return { router, languages };
}
test('the guard waits for bootstrap and preserves signed-out return routes', async () => {
  let finish: (u: typeof user | null) => void = () => {};
  const { router } = setup(() => new Promise(resolve => { finish = resolve; }));
  const loading = router.push('/r/Thing__c/001?x=1');
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(router.currentRoute.value.matched.length, 0);
  finish(null); await loading;
  assert.equal(router.currentRoute.value.path, '/signed-out');
  assert.equal(router.currentRoute.value.query.return, '#/r/Thing__c/001?x=1');
});
test('the guard canonicalizes object names, hides unknown objects and applies session language once', async () => {
  const { router, languages } = setup();
  await router.push('/o/thing__C/new?parent=Parent__c:001');
  assert.equal(router.currentRoute.value.path, '/o/Thing__c/new');
  assert.equal(router.currentRoute.value.query.parent, 'Parent__c:001');
  await router.push('/r/Thing__c/001'); assert.deepEqual(languages, ['iw']);
  await router.push('/o/Hidden__c'); assert.equal(router.currentRoute.value.name, 'not-found');
});
test('page effects focus the heading and announce its document title', () => {
  let focused = false;
  const heading = { textContent: 'Things', tabIndex: 0, focus: () => { focused = true; } };
  const announcement = { textContent: '' };
  const doc = { title: '', querySelector: () => heading, querySelectorAll: () => [], getElementById: () => announcement };
  updatePage(doc as unknown as Document);
  assert.equal(focused, true); assert.equal(heading.tabIndex, -1);
  assert.equal(doc.title, 'Things | SalesCompel'); assert.equal(announcement.textContent, doc.title);
});
test('with a modal open the page title comes from the topmost modal and focus stays put', () => {
  let focused = false;
  const heading = { textContent: 'Accounts', tabIndex: 0, focus: () => { focused = true; } };
  const announcement = { textContent: '' };
  const dialog = (title: string) => ({ querySelector: (s: string) => s === '[data-modal-title]' ? { textContent: ` ${title} ` } : null });
  const doc = { title: '', querySelector: () => heading, querySelectorAll: (s: string) => s === 'dialog[open]' ? [dialog('Account'), dialog('Edit Account')] : [], getElementById: () => announcement };
  updatePage(doc as unknown as Document);
  assert.equal(doc.title, 'Edit Account | SalesCompel'); assert.equal(announcement.textContent, doc.title);
  assert.equal(focused, false);
});
test('initial session expiry does not cancel the pending deep-link guard', async () => {
  const { sessionEndedRedirect } = await import('../src/app/routing.ts');
  assert.equal(sessionEndedRedirect({ path: '/', fullPath: '/', query: {}, matched: [] }, 'expired'), null);
  assert.deepEqual(sessionEndedRedirect({ path: '/r/Thing__c/001', fullPath: '/r/Thing__c/001', query: {}, matched: [{}] }, 'expired'), { path: '/signed-out', query: { return: '#/r/Thing__c/001', reason: 'expired' } });
});
test('first-load failure shows unavailable with the deep link and allows Retry to recover', async () => {
  let failed = true; let calls = 0;
  const { router } = setup(async () => { calls++; if (failed) throw new Error('offline'); return user; });
  await router.push('/r/Thing__c/001?x=1');
  assert.equal(router.currentRoute.value.path, '/unavailable');
  assert.equal(router.currentRoute.value.query.return, '/r/Thing__c/001?x=1');
  assert.equal(calls, 1);
  failed = false;
  await router.replace(String(router.currentRoute.value.query.return));
  assert.equal(router.currentRoute.value.fullPath, '/r/Thing__c/001?x=1');
});
test('closing a modal or changing only the query keeps focus where the closing modal put it', async () => {
  const { keepsNavigationFocus } = await import('../src/app/modal-layers.ts');
  const r = (fullPath: string, modal?: 'standard' | 'full') => ({ path: fullPath.split('?')[0]!, fullPath, params: {}, query: {}, meta: modal ? { modal } : {} });
  assert.equal(keepsNavigationFocus(r('/o/Account'), r('/r/Account/1', 'full')), true);
  assert.equal(keepsNavigationFocus(r('/o/Account'), r('/o/Account?viewEditor=new')), true);
  assert.equal(keepsNavigationFocus(r('/o/Contact'), r('/o/Account')), false);
  assert.equal(keepsNavigationFocus(r('/r/Account/1', 'full'), r('/o/Account')), false);
  let focused = false;
  const heading = { textContent: 'Accounts', tabIndex: 0, focus: () => { focused = true; } };
  const announcement = { textContent: '' };
  const body = {}, opener = { isConnected: true }, gone = { isConnected: false };
  const main = { contains: (el: unknown) => el === opener || el === gone };
  const doc = { title: '', body, activeElement: opener as unknown, querySelector: (s: string) => s === 'main' ? main : heading, querySelectorAll: () => [], getElementById: () => announcement };
  updatePage(doc as unknown as Document, true);
  assert.equal(focused, false); assert.equal(doc.title, 'Accounts | SalesCompel'); assert.equal(announcement.textContent, doc.title);
  for (const active of [body, gone, null]) {
    focused = false; doc.activeElement = active;
    updatePage(doc as unknown as Document, true);
    assert.equal(focused, true);
  }
  focused = false; doc.activeElement = opener;
  updatePage(doc as unknown as Document);
  assert.equal(focused, true);
});
