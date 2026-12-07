import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ApiError, api } from '../src/api.ts';
import {
  operators,
  filterValue,
  controlValue,
  writeView,
  filterError,
  viewGroups,
  draftChanged,
} from '../src/records/list-view-state.ts';
import type { Field } from '../src/api.ts';
import type { ListView } from '../src/records/list-views.ts';
const view: ListView = {
  id: 'x',
  developerName: 'Saved',
  label: 'Saved',
  builtin: null,
  ownedByMe: true,
  visibility: 'Everyone',
  filterScope: 'Mine',
  filters: [
    { field: 'Industry', operation: 'equals', value: 'Energy,Finance' },
  ],
  columns: ['Name', 'Industry'],
  sortField: 'Name',
  sortDirection: 'DESC',
};
test('operators follow server validation for picklists, textareas, booleans and multis', () => {
  assert.deepEqual(operators({ type: 'picklist' } as Field), [
    'equals',
    'notEqual',
  ]);
  assert.deepEqual(operators({ type: 'multipicklist' } as Field), [
    'includes',
    'excludes',
  ]);
  assert.deepEqual(operators({ type: 'boolean' } as Field), [
    'equals',
    'notEqual',
  ]);
  assert.ok(!operators({ type: 'textarea' } as Field).includes('lessThan'));
  assert.ok(operators({ type: 'string' } as Field).includes('startsWith'));
  assert.deepEqual(
    operators({ type: 'string', filterable: false } as Field),
    [],
  );
});
test('filter controls round-trip booleans, multi-values and date literals', () => {
  for (const [type, input, want] of [
    ['boolean', true, 'true'],
    ['multipicklist', ['A', 'B'], 'A,B'],
    ['date', 'LAST_N_DAYS:30', 'LAST_N_DAYS:30'],
  ] as const) {
    const f = { type } as Field;
    const value = filterValue(Array.isArray(input) ? [...input] : input);
    assert.equal(value, want);
    assert.deepEqual(controlValue(f, value), input);
  }
});
test('Save sends write fields only and preserves visibility; built-in updates send columns only', () => {
  assert.deepEqual(writeView(view), {
    developerName: 'Saved',
    label: 'Saved',
    visibility: 'Everyone',
    filterScope: 'Mine',
    filters: [
      { field: 'Industry', operation: 'equals', value: 'Energy,Finance' },
    ],
    columns: ['Name', 'Industry'],
    sortField: 'Name',
    sortDirection: 'DESC',
  });
  assert.deepEqual(writeView({ ...view, builtin: 'All' }), {
    columns: ['Name', 'Industry'],
  });
  assert.equal(
    writeView({ ...view, builtin: 'All' }, true).visibility,
    'Private',
  );
});
test('picker groups authoritative built-ins, owned views and shared views', () => {
  const groups = viewGroups([
    { ...view, id: 'shared', ownedByMe: false },
    { ...view, id: 'mine' },
    { ...view, id: 'builtin', builtin: 'All', ownedByMe: false },
  ]);
  assert.deepEqual(
    groups.map((g) => g.views.map((v) => v.id)),
    [['builtin'], ['mine'], ['shared']],
  );
});
test('filter integrity errors identify row 2 by localized key without message contents', () => {
  assert.deepEqual(
    filterError(new ApiError(400, 'FIELD_INTEGRITY_EXCEPTION', [], 2)),
    {
      key: 'listView.invalidFilter',
      row: 1,
      code: 'FIELD_INTEGRITY_EXCEPTION',
    },
  );
  assert.equal(
    filterError(new ApiError(403, 'INSUFFICIENT_ACCESS_OR_READONLY')).key,
    'listView.denied',
  );
});

test('API extracts only the fixed filter index; saves use candidate endpoints and never retain raw messages', async () => {
  const { bootstrap, signOut } = await import('../src/session.ts');
  const { saveView } = await import('../src/records/list-views.ts');
  const original = globalThis.fetch;
  const calls: { path: string; method: string; body: unknown }[] = [];
  let message = 'Invalid list view filter 2';
  try {
    globalThis.fetch = async (path, init) => {
      if (String(path) === '/candidate/session/token')
        return Response.json({
          accessToken: 'secret',
          expiresIn: 300,
          user: { id: 'u' },
        });
      calls.push({
        path: String(path),
        method: init?.method ?? 'GET',
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      });
      if (init?.method === 'POST')
        return Response.json({ id: 'new' }, { status: 201 });
      if (init?.method === 'PATCH') return new Response(null, { status: 204 });
      return Response.json(
        [{ errorCode: 'FIELD_INTEGRITY_EXCEPTION', message }],
        { status: 400 },
      );
    };
    await bootstrap();
    assert.deepEqual(await saveView('Account', writeView(view)), { id: 'new' });
    await saveView('Account', writeView(view), 'x');
    assert.equal(
      calls[0]?.path,
      '/services/data/v65.0/candidate/sobjects/Account/listviews',
    );
    assert.equal(
      calls[1]?.path,
      '/services/data/v65.0/candidate/sobjects/Account/listviews/x',
    );
    assert.equal((calls[1]?.body as any).visibility, 'Everyone');
    for (const [text, index] of [
      ['Invalid list view filter 2', 2],
      ['Invalid list view filter 10', 10],
      ['Invalid list view filter 11', undefined],
      ['Invalid list view filter 2 secret', undefined],
      ['secret Invalid list view filter 2', undefined],
      ['Invalid list view filter 02', undefined],
      ['Invalid list view filter 2\n', undefined],
    ] as const) {
      message = text;
      await assert.rejects(api('failure'), (e) => {
        assert.ok(e instanceof ApiError);
        assert.equal(e.filterIndex, index);
        assert.equal(e.message, 'FIELD_INTEGRITY_EXCEPTION');
        assert.ok(!JSON.stringify(e).includes(text));
        return true;
      });
    }
  } finally {
    globalThis.fetch = async () => new Response(null, { status: 204 });
    await signOut();
    globalThis.fetch = original;
  }
});

test('editor renders Everyone without a permission source, protects built-ins, and localizes in all five catalogs', async () => {
  const { createServer } = await import('vite');
  const { fileURLToPath } = await import('node:url');
  const { readFile } = await import('node:fs/promises');
  const { createSSRApp, h } = await import('vue');
  const { renderToString } = await import('vue/server-renderer');
  const server = await createServer({
    root: fileURLToPath(new URL('../', import.meta.url)),
    cacheDir: '/tmp/p42-task8-vite-cache',
    optimizeDeps: { noDiscovery: true, include: [] },
    server: { middlewareMode: true, watch: null, ws: false },
    appType: 'custom',
  });
  try {
    const { default: Editor } = await server.ssrLoadModule(
      '/src/records/ListViewEditor.vue',
    );
    const { default: FilterRow } = await server.ssrLoadModule(
      '/src/records/FilterRow.vue',
    );
    const { default: Picker } = await server.ssrLoadModule(
      '/src/records/ListViewPicker.vue',
    );
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const fields = [
      { name: 'Name', label: 'Name', type: 'string', sortable: true },
      {
        name: 'Industry',
        label: 'Industry',
        type: 'picklist',
        picklistValues: [{ active: true, value: 'Energy', label: 'Energy' }],
      },
    ];
    const english = JSON.parse(
      await readFile(
        new URL('../../locales/messages/en_US.json', import.meta.url),
        'utf8',
      ),
    );
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(
        await readFile(
          new URL(`../../locales/messages/${code}.json`, import.meta.url),
          'utf8',
        ),
      );
      for (const key of Object.keys(english).filter((k) =>
        k.startsWith('listView.'),
      ))
        assert.ok(messages[key], `${code}: ${key}`);
      i18n.global.setLocaleMessage(code, { ...messages });
      i18n.global.locale.value = code;
      let app = createSSRApp({
        render: () => h(Editor, { object: 'Account', view, fields }),
      });
      app.use(i18n);
      let html = await renderToString(app);
      assert.match(html, /<option value="Everyone"[^>]* selected>/);
      assert.ok(html.includes(messages['listView.everyone']));
      assert.ok(!html.includes('listView.'));
      assert.ok(html.includes(messages['listView.ascending']));
      assert.ok(html.includes(messages['listView.descending']));
      const sharedApp = createSSRApp({
        render: () =>
          h(Editor, {
            object: 'Account',
            view: { ...view, ownedByMe: false },
            fields,
          }),
      });
      sharedApp.use(i18n);
      const sharedHTML = await renderToString(sharedApp);
      const deleteButton = [
        ...sharedHTML.matchAll(/<button\b([^>]*)>([\s\S]*?)<\/button>/g),
      ].find((b) => b[2]!.trim() === messages['listView.delete']);
      assert.ok(deleteButton, code);
      assert.match(deleteButton[1]!, /\bdisabled\b/);

      app = createSSRApp({
        render: () =>
          h(Editor, {
            object: 'Account',
            view: { ...view, builtin: 'All' },
            fields,
          }),
      });
      app.use(i18n);
      html = await renderToString(app);
      assert.ok(html.includes(messages['listView.builtinHint']));
      assert.doesNotMatch(html, /name=".*owner/i);
      assert.match(html, /<input[^>]*disabled/);
      assert.ok(!html.includes(messages['listView.delete']));
      const rowApp = createSSRApp({
        render: () =>
          h(FilterRow, {
            modelValue: {
              field: 'Unavailable',
              operation: 'equals',
              value: 'private-filter-value',
            },
            fields,
            index: 1,
            disabled: false,
            error: messages['listView.invalidFilter'],
          }),
      });
      rowApp.use(i18n);
      const rowHTML = await renderToString(rowApp);
      assert.ok(rowHTML.includes(messages['listView.invalidFilter']), code);
      assert.ok(!rowHTML.includes('private-filter-value'));

      app = createSSRApp({
        render: () =>
          h(Picker, {
            views: [
              { ...view, builtin: 'All' },
              view,
              { ...view, id: 'shared', ownedByMe: false },
            ],
            selected: 'x',
            disabled: false,
          }),
      });
      app.use(i18n);
      html = await renderToString(app);
      assert.ok(
        html.indexOf(messages['listView.builtins']) <
          html.indexOf(messages['listView.myViews']),
      );
      assert.ok(
        html.indexOf(messages['listView.myViews']) <
          html.indexOf(messages['listView.sharedViews']),
      );
    }
  } finally {
    await server.close();
  }
});

test('recent IDs determine membership as well as order; inaccessible rows are dropped', async () => {
  const { orderRecent } = await import('../src/records/list-view-state.ts');
  assert.deepEqual(
    orderRecent(
      [{ Id: 'a' }, { Id: 'b' }, { Id: 'unexpected' }],
      ['b', 'missing', 'a'],
    ),
    [{ Id: 'b' }, { Id: 'a' }],
  );
});

test('opening an editor uses saved sort, and custom shared views cannot be edited or deleted', async () => {
  const { editorView, canEditView, canDeleteView } =
    await import('../src/records/list-view-state.ts');
  const state = {
    views: { selected: view },
    sort: 'Industry',
    direction: 'ASC',
  };
  const draft = editorView(state);
  assert.equal(draft?.sortField, 'Name');
  assert.equal(draft?.sortDirection, 'DESC');
  assert.equal(canEditView({ ...view, ownedByMe: false }), false);
  assert.equal(canDeleteView({ ...view, ownedByMe: false }), false);
  assert.equal(
    canEditView({ ...view, builtin: 'All', ownedByMe: false }),
    true,
  );
  assert.equal(canDeleteView({ ...view, builtin: 'All' }), false);
});

test('draftChanged ignores a fresh copy and notices changed columns', () => {
  const copy = (v: ListView): ListView => ({
    ...v,
    filters: v.filters.map((f) => ({ ...f })),
    columns: [...v.columns],
  });
  const draft = copy(view);
  assert.equal(draftChanged(view, draft), false);
  draft.columns.push('Phone');
  assert.equal(draftChanged(view, draft), true);
});
test('the editor root is a standard modal titled for a new view', async () => {
  const { createServer } = await import('vite');
  const { fileURLToPath } = await import('node:url');
  const { createSSRApp, h } = await import('vue');
  const { renderToString } = await import('vue/server-renderer');
  const server = await createServer({
    root: fileURLToPath(new URL('../', import.meta.url)),
    cacheDir: '/tmp/p42-task8-vite-cache',
    optimizeDeps: { noDiscovery: true, include: [] },
    server: { middlewareMode: true, watch: null, ws: false },
    appType: 'custom',
  });
  try {
    const { default: Editor } = await server.ssrLoadModule(
      '/src/records/ListViewEditor.vue',
    );
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    i18n.global.setLocaleMessage('en_US', { 'listView.create': 'New View' });
    i18n.global.locale.value = 'en_US';
    const app = createSSRApp({
      render: () =>
        h(Editor, { object: 'Account', view: { ...view, id: '' }, fields: [] }),
    });
    app.use(i18n);
    const html = await renderToString(app);
    assert.match(html, /<dialog class="sc-modal standard"/);
    assert.match(html, /<h2[^>]*>New View(?:<!---->)?<\/h2>/);
  } finally {
    await server.close();
  }
});

test('a failed save shows the localized message with the error code isolated', async (t) => {
  const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const fetchBefore = globalThis.fetch;
  globalThis.fetch = (async (path: string, init?: RequestInit) => {
    if (String(path).endsWith('/session/token'))
      return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'PATCH')
      return Response.json([{ errorCode: 'INVALID_FIELD', message: 'private' }], { status: 400 });
    return Response.json({});
  }) as typeof fetch;
  const session = await server.ssrLoadModule('/src/session.ts');
  await session.bootstrap();
  t.after(async () => {
    globalThis.fetch = async () => new Response(null, { status: 204 });
    await session.signOut();
    globalThis.fetch = fetchBefore;
  });
  const { root } = await mountSfc('/src/records/ListViewEditor.vue', { object: 'Account', view, fields: [] }, t, server);
  const form = root.find('form')[0]!;
  await form.props.onSubmit({ preventDefault() {} });
  for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r));
  const alert = root.find('p').find((p) => p.props.role === 'alert')!;
  const [message, code] = alert.find('bdi');
  assert.equal(message!.text, 'listView.saveError');
  assert.equal(code!.text, 'INVALID_FIELD');
  assert.equal(code!.props.dir, 'ltr');
});
