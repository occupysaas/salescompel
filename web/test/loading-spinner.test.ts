import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { join, relative } from 'node:path';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';

const src = fileURLToPath(new URL('../src/', import.meta.url));
const component = 'app/LoadingSpinner.vue';

async function withServer(run: (load: (path: string) => Promise<any>, render: (c: unknown, props: Record<string, unknown>) => Promise<string>) => Promise<void>) {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
    i18n.global.locale.value = 'en_US';
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const render = (c: unknown, props: Record<string, unknown>) => { const app = createSSRApp({ render: () => h(c as never, props) }); app.use(router).use(i18n); return renderToString(app); };
    await run(async path => (await server.ssrLoadModule(path)).default, render);
  } finally { await server.close(); }
}

const status = /<span class="p-loading[^"]*"[^>]*role="status" aria-label="Loading…"[^>]*>/g;

test('the spinner is a status named Loading…, with the text, a steady height and no rotation under reduced motion', async () => {
  await withServer(async (load, render) => {
    const Spinner = await load(`/src/${component}`);
    const block = await render(Spinner, {});
    assert.equal(block.match(status)?.length, 1);
    assert.match(block, /class="p-spinner"[^>]*aria-hidden="true"/);
    assert.match(block, />Loading…<\/span>/);
    assert.doesNotMatch(block, /p-loading-inline|p-sr-only/);
    const inline = await render(Spinner, { inline: true, hideText: true });
    assert.match(inline, /class="p-loading p-loading-inline"/);
    assert.match(inline, /class="p-sr-only p-loading-text"[^>]*>Loading…</);
    const quiet = await render(Spinner, { inline: true, quiet: true });
    assert.doesNotMatch(quiet, /role="status"/); assert.match(quiet, /^<span class="p-loading p-loading-inline" aria-hidden="true"/);
  });
  const source = await readFile(join(src, component), 'utf8');
  assert.match(source, /min-block-size: 6rem/, 'the block spinner keeps a steady height');
  assert.match(source, /@media \(prefers-reduced-motion: reduce\) \{\s*\.p-spinner \{ animation: none; \}/);
  assert.match(source, /var\(--p-accent\)/); assert.match(source, /var\(--p-hair\)/);
});

// Finds a role="status" element whose own content renders the loading text: a one-off spinner.
export function oneOffSpinners(source: string): string[] {
  const found: string[] = [];
  for (const open of source.matchAll(/<([a-zA-Z][\w-]*)\b[^>]*\brole="status"[^>]*>/g)) {
    const close = source.indexOf(`</${open[1]}>`, open.index! + open[0].length);
    const body = source.slice(open.index!, close < 0 ? undefined : close);
    if (/['"](?:state|search)\.loading['"]/.test(body)) found.push(open[0]);
  }
  return found;
}

test('no component outside the shared spinner renders its own Loading… status', async () => {
  assert.equal(oneOffSpinners(`<p v-if="x"\n  role="status">{{ t('state.loading') }}</p>`).length, 1, 'the check itself can fail');
  assert.equal(oneOffSpinners(`<p role="status">{{ t('list.empty') }}</p><h1>{{ t('state.loading') }}</h1>`).length, 0);
  const files: string[] = [];
  for (const entry of await readdir(src, { recursive: true })) if (entry.endsWith('.vue')) files.push(join(src, entry));
  assert.ok(files.length > 40);
  const offenders: string[] = [];
  for (const file of files) {
    const path = relative(src, file);
    if (path === component) continue;
    for (const tag of oneOffSpinners(await readFile(file, 'utf8'))) offenders.push(`${path}: ${tag}`);
  }
  assert.deepEqual(offenders, [], 'use LoadingSpinner (docs/ui-ux.md, "Loading")');
});

test('a list loading with no rows is the spinner; with rows on screen the spinner takes the Load more button\'s place', async () => {
  await withServer(async (load, render) => {
    const Related = await load('/src/records/RelatedTable.vue');
    const rows = [{ Id: '003000000000001AAA', Name: 'Ada' }];
    const base = { columns: [{ name: 'Name', label: 'Name', type: 'string', nameField: true }], related: { sobject: 'Contact', label: 'Contacts' }, description: {}, currency: 'USD', error: '' };
    let html = await render(Related, { state: { ...base, rows: [], loading: true, hasMore: false } });
    assert.match(html, /aria-busy="true"/); assert.equal(html.match(status)?.length, 1);
    assert.doesNotMatch(html, /p-loading-inline/); assert.doesNotMatch(html, /<table/); assert.doesNotMatch(html, /No records/);
    // Load more, or a refresh after a modal closed: the rows stay, so focus can return to them.
    html = await render(Related, { state: { ...base, rows, loading: true, hasMore: true } });
    assert.match(html, /aria-busy="true"/); assert.match(html, /<table/); assert.match(html, /Ada/);
    assert.equal(html.match(status)?.length, 1); assert.match(html, /p-loading-inline/); assert.doesNotMatch(html, /Load more/);
    assert.ok(html.indexOf('p-loading-inline') > html.indexOf('</table>'), 'the spinner sits where the button was, after the rows');
    html = await render(Related, { state: { ...base, rows, loading: false, hasMore: true } });
    assert.match(html, /aria-busy="false"/); assert.doesNotMatch(html, status); assert.match(html, /Load more/);

    const List = await load('/src/records/ObjectListView.vue');
    const { ObjectListState } = await import('../src/records/list-state.ts');
    const list = new ObjectListState(); list.object = 'Account';
    list.description = { labelPlural: 'Accounts', createable: false } as never;
    list.columns = [{ name: 'Name', label: 'Name', type: 'string' }] as never;
    list.loading = true;
    html = await render(List, { state: list });
    assert.match(html, /<section aria-busy="true"/); assert.equal(html.match(status)?.length, 1); assert.doesNotMatch(html, /<table|No records/);
    list.rows = [{ Id: '001000000000001AAA', Name: 'Acme' }] as never;
    html = await render(List, { state: list });
    assert.match(html, /Acme/); assert.match(html, /p-loading-inline/); assert.equal(html.match(status)?.length, 1);
  });
});

test('each dashboard component shows its own spinner until the run arrives', async () => {
  await withServer(async (load, render) => {
    const View = await load('/src/analytics/DashboardView.vue');
    const { DashboardState } = await import('../src/analytics/dashboard-state.ts');
    const state = new DashboardState();
    state.loading = true;
    let html = await render(View, { id: 'd', state });
    assert.match(html, /<section aria-busy="true"/); assert.equal(html.match(status)?.length, 1); assert.doesNotMatch(html, /<article/);
    state.dashboard = { id: 'd', label: 'Pipeline', canEdit: false, components: [0, 1, 2].map(i => ({ type: 'Metric', title: `Card ${i}`, reportId: 'r', measure: -1 })) } as never;
    html = await render(View, { id: 'd', state });
    const cards = [...html.matchAll(/<article\b([^>]*)>([\s\S]*?)<\/article>/g)];
    assert.equal(cards.length, 3);
    for (const [, attrs, body] of cards) { assert.match(attrs!, /aria-busy="true"/); assert.equal(body!.match(status)?.length, 1); }
    assert.equal(html.match(status)?.length, 3, 'the page spinner gives way to the components\' own');
    // The run arrived but measure formats are still loading: the cards stay busy rather than reformat.
    state.result = { ranAt: '2026-12-12T00:00:00Z', components: [0, 1, 2].map(() => ({ status: 'ok', value: '5', rows: [], more: 0 })) } as never;
    html = await render(View, { id: 'd', state });
    assert.equal(html.match(status)?.length, 3); assert.doesNotMatch(html, />5</);
    state.loading = false; state.result = { ranAt: '2026-12-12T00:00:00Z', components: [0, 1, 2].map(() => ({ status: 'ok', value: '5', rows: [], more: 0 })) } as never;
    html = await render(View, { id: 'd', state });
    assert.doesNotMatch(html, status); assert.doesNotMatch(html, /aria-busy="true"/);
    // A dashboard with no components keeps the page spinner until the run answers.
    state.dashboard = { id: 'd', label: 'Pipeline', canEdit: false, components: [] } as never; state.result = null; state.loading = true;
    html = await render(View, { id: 'd', state });
    assert.equal(html.match(status)?.length, 1); assert.match(html, /<section aria-busy="true"/);
  });
});

test('a dashboard that fails after its layout arrived drops the layout', async () => {
  const { DashboardState } = await import('../src/analytics/dashboard-state.ts');
  let seen: unknown;
  const state = new DashboardState(async path => {
    if (path.endsWith('/run')) { seen = state.dashboard; throw new Error('boom'); }
    return { id: 'd', label: 'Pipeline', components: [] };
  }, async () => 'USD');
  await state.load('d');
  assert.ok(seen, 'the layout shows while the run is pending');
  assert.equal(state.dashboard, null); assert.ok(state.error); assert.equal(state.loading, false);
});
