import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createMemoryHistory, createRouter, RouterView } from 'vue-router';

test('Cancel leaves without asking, and an aborted close asks again afterwards', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, ws: false, watch: null } });
  try {
    const { useModalLeaveGuard } = await server.ssrLoadModule('/src/app/modal-leave-guard.ts');
    let guard: ReturnType<typeof useModalLeaveGuard>;
    let asked = 0, closes = 0, answer = false;
    const page = { setup() { guard = useModalLeaveGuard({ requestClose: async () => { asked++; return answer; }, dirty: () => true, close: async () => { closes++; await router.push('/other').catch(() => {}); } }); return () => h('div'); } };
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: page }, { path: '/other', component: { render: () => h('p') } }] });
    await router.push('/');
    await renderToString(createSSRApp({ render: () => h(RouterView) }).use(router));
    // Cancel: no confirmation, and the navigation goes through.
    await guard!.discard();
    assert.equal(asked, 0); assert.equal(closes, 1); assert.equal(router.currentRoute.value.path, '/other');
    await router.push('/');
    // A close that navigates nowhere (refused elsewhere) must not leave the guard disabled.
    const stay = router.beforeEach(to => to.path === '/other' ? false : undefined);
    await guard!.discard();
    stay();
    assert.equal(router.currentRoute.value.path, '/');
    answer = false;
    await router.push('/other');
    assert.equal(asked, 1); assert.equal(router.currentRoute.value.path, '/');
    // A guard-driven close event doesn't start a second navigation.
    const before = closes;
    answer = true; await router.push('/other');
    assert.equal(asked, 2); assert.equal(closes, before); assert.equal(router.currentRoute.value.path, '/other');
  } finally { await server.close(); }
});
