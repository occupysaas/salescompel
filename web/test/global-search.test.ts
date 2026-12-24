import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { SearchState } from '../src/search/search-state.ts';
test('arrows change active descendant; Enter opens record or all results; Escape closes', () => {
  const s = new SearchState(); s.text = 'acme'; s.expanded = true;
  s.rows = [0, 1].map(i => ({ Id: `00100000000000${i}AAA`, Name: 'Acme', attributes: { type: 'Account', url: '' } }));
  assert.equal(s.activeId, undefined); s.key('ArrowDown'); assert.equal(s.activeId, 'global-search-option-0');
  s.key('ArrowDown'); assert.equal(s.activeId, 'global-search-option-1');
  s.key('ArrowUp'); assert.equal(s.key('Enter'), '/r/Account/001000000000000AAA');
  s.expanded = true; s.active = -1; assert.equal(s.key('Enter'), '/search?q=acme');
  s.expanded = true; s.setType('Account'); assert.equal(s.key('Enter'), '/search?q=acme&type=Account');
  s.expanded = true; s.key('Escape'); assert.equal(s.expanded, false); assert.equal(s.activeId, undefined);
});
test('combobox binds ARIA and keyboard handlers; results and header render data as text', async () => {
  const source = await readFile(new URL('../src/search/GlobalSearch.vue', import.meta.url), 'utf8');
  for (const token of ['role="combobox"', ':aria-expanded=', 'aria-controls=', ':aria-activedescendant=', 'role="listbox"', 'role="option"', '@keydown=', '@focus=']) assert.ok(source.includes(token), token);
  for (const name of ['GlobalSearch', 'SearchResults']) assert.doesNotMatch(await readFile(new URL(`../src/search/${name}.vue`, import.meta.url), 'utf8'), /v-html/);
});

test('rendered combobox tracks keyboard selection and safely renders results in all five locales', async () => {
  const { fileURLToPath } = await import('node:url');
  const { createServer } = await import('vite');
  const { createSSRApp, h } = await import('vue');
  const { renderToString } = await import('vue/server-renderer');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Search } = await server.ssrLoadModule('/src/search/GlobalSearch.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const s = new SearchState(); s.text = 'acme'; s.expanded = true;
    s.objects = [{ name: 'Account', label: 'Localized accounts', fields: ['Id', 'Name'] }];
    s.rows = [{ Id: '001000000000001AAA', Name: '<img src=x onerror=alert(1)>', attributes: { type: 'Account', url: 'https://evil.invalid' } }];
    async function render() { const app = createSSRApp({ render: () => h(Search, { state: s }) }); app.use(router).use(i18n); return renderToString(app); }
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      let html = await render();
      assert.ok(html.includes(messages['search.label']), code);
      // The type drop-down has its own name and offers All first.
      assert.match(html, new RegExp(`<select[^>]*aria-label="${messages['search.type']}"`), code);
      assert.match(html, new RegExp(`<option value=""[^>]*>${messages['search.all']}</option>`), code);
      assert.ok(html.includes('Localized accounts'));
      assert.equal((html.match(/role="status"/g) ?? []).length, 1);
      assert.match(html, /aria-expanded="true"/); assert.match(html, /role="listbox"/); assert.doesNotMatch(html, /<img/); assert.match(html, /&lt;img/);
      s.key('ArrowDown'); html = await render(); assert.match(html, /aria-activedescendant="global-search-option-0"/); assert.match(html, /aria-selected="true"/);
      s.key('Escape'); html = await render(); assert.match(html, /aria-expanded="false"/); assert.doesNotMatch(html, /aria-activedescendant=/);
      assert.equal((html.match(/role="status"/g) ?? []).length, 1);
      // While searching, the always-present live region says Loading…, the popup's spinner is a quiet picture, and the listbox is busy.
      s.expanded = true; s.loading = true; html = await render();
      assert.match(html, new RegExp(`<p class="search-status" role="status"[^>]*>${messages['state.loading']}</p>`)); assert.match(html, /role="listbox"[^>]*aria-busy="true"/);
      assert.match(html, /<span class="p-loading p-loading-inline" aria-hidden="true"/);
      assert.equal((html.match(/role="status"/g) ?? []).length, 1);
      s.loading = false; s.message = 'search.tooShort'; html = await render(); assert.ok(html.includes(messages['search.tooShort']));
      s.message = '';
      s.expanded = true;
    }
  } finally { await server.close(); }
});

test('search route passes q and allows updates without changing the path', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const component = {};
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ searchResults: component }) });
  await router.push('/search?q=acme');
  const route = router.currentRoute.value.matched.at(-1)!;
  assert.equal(route.components?.default, component);
  const props = route.props.default as (to: typeof router.currentRoute.value) => { q: string; type: string };
  assert.equal(props(router.currentRoute.value).q, 'acme');
  assert.equal(props(router.currentRoute.value).type, '');
  await router.push('/search?q=acme&type=Account'); assert.equal(props(router.currentRoute.value).type, 'Account');
  await router.push('/search?q=other'); assert.equal(props(router.currentRoute.value).q, 'other');
});

test('keyboard handling preserves IME events and closed-popup Escape defaults', async () => {
  const { handleSearchKey } = await import('../src/search/search-state.ts');
  const s = new SearchState(); s.text = 'acme'; s.expanded = true;
  let prevented = 0;
  const event = (key: string, isComposing = false) => ({ key, isComposing, preventDefault() { prevented++; } });
  for (const key of ['Enter', 'ArrowDown', 'Escape']) assert.equal(handleSearchKey(event(key, true), s), undefined);
  assert.equal(prevented, 0); assert.equal(s.expanded, true); assert.equal(s.active, -1);
  handleSearchKey(event('Escape'), s); assert.equal(prevented, 1); assert.equal(s.expanded, false);
  handleSearchKey(event('Escape'), s); assert.equal(prevented, 1);
  assert.equal(handleSearchKey(event('Enter'), s), '/search?q=acme'); assert.equal(prevented, 2);
});

test('header keeps one persistent status outside the popup and omits absent secondary text', async () => {
  const source = await readFile(new URL('../src/search/GlobalSearch.vue', import.meta.url), 'utf8');
  assert.equal((source.match(/role="status"/g) ?? []).length, 1);
  assert.ok(source.indexOf('role="status"') < source.indexOf('<div v-if="state.expanded"'));
  assert.match(source, /v-if="state.secondary\(row\)"/);
  const results = await readFile(new URL('../src/search/SearchResults.vue', import.meta.url), 'utf8');
  assert.match(results, /v-for="group in state.groups"/);
  assert.match(results, /v-if="state.secondary\(row\)"/);
});
