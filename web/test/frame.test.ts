import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { createI18n } from 'vue-i18n';
import { createPinia } from 'pinia';

test('rendered navigation marks the current destination once', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t7-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null }, appType: 'custom' });
  try {
    const { default: NavItem } = await server.ssrLoadModule('/src/app/NavItem.vue');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/r/:object/:id', component: { render: () => null } }, { path: '/o/:object', component: { render: () => null } }] });
    await router.push('/o/Thing__c');
    const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
    installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {}, replaceState() {} } });
    const app = createSSRApp({ render: () => h('nav', [
      h(NavItem, { item: { key: 'thing', label: 'Things', literalLabel: true, object: 'Thing__c', path: '/o/Thing__c' } }),
      h(NavItem, { item: { key: 'duplicate', label: 'Things again', literalLabel: true, object: 'Other__c', path: '/o/Other__c' } }),
    ]) });
    app.use(createPinia()).use(router).use(createI18n({ legacy: false, locale: 'en', messages: { en: {} } }));
    const html = await renderToString(app);
    assert.match(html, /<a(?=[^>]*aria-current="page")(?=[^>]*href="\/o\/Thing__c")[^>]*>/);
    assert.doesNotMatch(html, /<button/);
    assert.equal((html.match(/<a /g) ?? []).length, 2);
    assert.equal((html.match(/aria-current="page"/g) ?? []).length, 1);
    await router.push('/r/Thing__c/001');
    assert.doesNotMatch(await renderToString(app), /aria-current="page"/);
  } finally { await server.close(); }
});

test('app frame renders a skip link and header, navigation and main landmarks', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t7-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null }, appType: 'custom' });
  try {
    const { default: Frame } = await server.ssrLoadModule('/src/app/AppFrame.vue');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { render: () => h('h1', 'Home') } }] }); await router.push('/');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
    installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {}, replaceState() {} } });
    const app = createSSRApp(Frame); app.use(createPinia()).use(router).use(i18n);
    const html = await renderToString(app);
    assert.match(html, /href="#main"/); assert.match(html, /<header /); assert.match(html, /<nav /); assert.match(html, /<main id="main"/);
    assert.doesNotMatch(html, /Exploratory prototype|Sample workspace|Reset sample/);
  } finally { await server.close(); }
});

test('the tiles mark the area of the page, whose menu alone shows', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t7-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null }, appType: 'custom' });
  try {
    const { default: Navigation } = await server.ssrLoadModule('/src/app/AppNavigation.vue');
    const { objects } = await server.ssrLoadModule('/src/app/catalog.ts');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8'))); i18n.global.locale.value = 'en_US';
    objects.value = ['Lead', 'Contact', 'Thing__c'].map(name => ({ name, label: name, labelPlural: `${name}s`, queryable: true, createable: true }));
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { render: () => null } }] });
    installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {}, replaceState() {} } });
    const render = async (path: string) => {
      await router.push(path);
      const app = createSSRApp(Navigation); app.use(createPinia()).use(router).use(i18n); return renderToString(app);
    };
    const pressed = (html: string) => [...html.matchAll(/<button(?=[^>]*aria-controls="app-nav-menu")(?=[^>]*aria-expanded="true")[^>]*>[\s\S]*?<span>([^<]*)<\/span>/g)].map(m => m[1]);
    let html = await render('/o/Lead');
    assert.equal((html.match(/<button[^>]*aria-controls="app-nav-menu"/g) ?? []).length, 4);
    assert.deepEqual(pressed(html), ['Sales']);
    assert.match(html, /<a(?=[^>]*aria-current="page")(?=[^>]*href="\/o\/Lead")[^>]*>/);
    assert.equal((html.match(/aria-current="page"/g) ?? []).length, 1);
    assert.match(html, /Thing__cs/); assert.doesNotMatch(html, /href="\/list-emails"/);
    html = await render('/list-emails'); assert.deepEqual(pressed(html), ['Marketing']);
    html = await render('/'); assert.deepEqual(pressed(html), []);
    assert.match(html, /<a(?=[^>]*aria-current="page")(?=[^>]*href="\/")[^>]*>/); assert.doesNotMatch(html, /href="\/o\/Lead"/);
  } finally { await server.close(); }
});
