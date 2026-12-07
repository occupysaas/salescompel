import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { createI18n } from 'vue-i18n';
import { createPinia } from 'pinia';

test('rendered navigation has disabled planned items and a current live destination', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t7-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null }, appType: 'custom' });
  try {
    const { default: NavItem } = await server.ssrLoadModule('/src/app/NavItem.vue');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/r/:object/:id', component: { render: () => null } }, { path: '/o/:object', component: { render: () => null } }] });
    await router.push('/o/Thing__c');
    const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
    installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {}, replaceState() {} } });
    const app = createSSRApp({ render: () => h('nav', [
      h(NavItem, { item: { key: 'thing', label: 'Things', literalLabel: true, object: 'Thing__c', path: '/o/Thing__c', state: 'live' } }),
      h(NavItem, { item: { key: 'duplicate', label: 'Things again', literalLabel: true, object: 'Thing__c', path: '/o/Thing__c', state: 'live', currentEligible: false } }),
      h(NavItem, { item: { key: 'later', label: 'Later', literalLabel: true, state: 'planned' } }),
    ]) });
    app.use(createPinia()).use(router).use(createI18n({ legacy: false, locale: 'en', messages: { en: { 'preview.planned': 'Planned' } } }));
    const html = await renderToString(app);
    assert.match(html, /<a(?=[^>]*aria-current="page")(?=[^>]*href="\/o\/Thing__c")[^>]*>/);
    assert.match(html, /aria-disabled="true" disabled/);
    assert.match(html, />Planned<\/span>/);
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

test('a collapsed group holding the current page renders open, with its link current', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-t7-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null }, appType: 'custom' });
  try {
    const { default: NavItem } = await server.ssrLoadModule('/src/app/NavItem.vue');
    const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
    const { usePreferencesStore } = await server.ssrLoadModule('/src/stores/preferences.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/o/:object', component: { render: () => null } }] });
    installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {}, replaceState() {} } });
    await router.push('/o/Lead');
    const pinia = createPinia();
    const app = createSSRApp({ render: () => h('nav', [
      h(NavItem, { item: { key: 'sales', label: 'Sales', literalLabel: true, state: 'planned', children: [
        { key: 'leads', label: 'Leads', literalLabel: true, object: 'Lead', path: '/o/Lead', state: 'live', currentEligible: true },
      ] } }),
      h(NavItem, { item: { key: 'service', label: 'Service', literalLabel: true, state: 'planned', children: [
        { key: 'cases', label: 'Cases', literalLabel: true, state: 'planned' },
      ] } }),
    ]) });
    app.use(pinia).use(router).use(createI18n({ legacy: false, locale: 'en', messages: { en: { 'preview.itemNavigation': 'Toggle {item}', 'preview.planned': 'Planned' } } }));
    usePreferencesStore(pinia).collapsedGroups = ['sales', 'service'];
    const html = await renderToString(app);
    assert.match(html, /<button(?=[^>]*aria-expanded="true")(?=[^>]*aria-label="Toggle Sales")[^>]*>/);
    assert.match(html, /<button(?=[^>]*aria-expanded="false")(?=[^>]*aria-label="Toggle Service")[^>]*>/);
    assert.match(html, /<a(?=[^>]*aria-current="page")(?=[^>]*href="\/o\/Lead")[^>]*>/);
  } finally { await server.close(); }
});
