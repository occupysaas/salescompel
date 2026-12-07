import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { watch, reactive, createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { liveNavigation, navigation } from '../src/app/navigation.ts';
import { stageErrorLocation } from '../src/records/path-state.ts';
import { RecordState } from '../src/records/record-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
const stages = [
  { ApiName: 'start', MasterLabel: 'Start label', SortOrder: 1, IsClosed: false, IsWon: false },
  { ApiName: 'next', MasterLabel: 'Next label', SortOrder: 2, IsClosed: false, IsWon: false },
  { ApiName: 'won', MasterLabel: 'Won label', SortOrder: 3, IsClosed: true, IsWon: true },
  { ApiName: 'lost', MasterLabel: 'Lost label', SortOrder: 4, IsClosed: true, IsWon: false },
];
test('SSR path has a current ordered step, hides actions without edit and renders localized choices', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p38-t5-sales-path-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Path } = await server.ssrLoadModule('/src/records/SalesPath.vue');
    const { default: Dialog } = await server.ssrLoadModule('/src/records/CloseStageDialog.vue');
    const { default: View } = await server.ssrLoadModule('/src/records/RecordView.vue');
    const { default: Related } = await server.ssrLoadModule('/src/records/RelatedList.vue');
    const { i18n, language } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    async function render(component: any, props: any) { const app = createSSRApp({ render: () => h(component, props) }); app.use(router).use(i18n); return renderToString(app); }
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code; language.value = code;
      for (const key of ['markComplete', 'markCurrent', 'closed', 'closeTitle', 'closeWon', 'closeLost', 'save', 'cancel', 'label']) assert.ok(messages[`path.${key}`]);
      const html = await render(Path, { stages, current: 'start', canEdit: false, busy: false });
      assert.ok(html.includes(messages['path.label']));
      assert.match(html, code === 'iw' ? /dir="rtl"/ : /dir="ltr"/);
      assert.match(html, /<ol/); assert.match(html, /aria-current="step"/); assert.match(html, /Start label/);
      assert.doesNotMatch(html, /Mark Stage as Complete|data-path-action/);
      assert.doesNotMatch(html, /<dialog/);
      assert.match(html, /aria-disabled="true"/);
      assert.doesNotMatch(html, /aria-pressed=|<button[^>]* disabled/);
      const closed = await render(Path, { stages, current: 'lost', canEdit: false, busy: false });
      assert.match(closed, /aria-current="step"[^>]*><bdi[^>]*>Lost label/);
      const editable = await render(Path, { stages, current: 'start', canEdit: true, busy: false });
      assert.match(editable, /data-path-action/);
      const dialog = await render(Dialog, { stages, busy: false, error: '' });
      assert.match(dialog, /Won label/); assert.match(dialog, /Lost label/);
      assert.doesNotMatch(await render(Dialog, { stages, busy: false, error: 'INVALID_STAGE' }), /role="alert"/);
    }
    // Verify the read-only browser assertions without launching a browser.
    i18n.global.locale.value = 'en_US'; language.value = 'en_US';
    const names = ['Qualify', 'Meet & Present', 'Propose', 'Negotiate', 'Closed Won', 'Closed Lost'];
    const seeded = names.map((name, index) => ({ ApiName: name, MasterLabel: name, SortOrder: index + 1, IsClosed: index >= 4, IsWon: index === 4 }));
    const readOnlyPath = await render(Path, { stages: seeded, current: 'Qualify', canEdit: false, busy: false });
    const buttons = [...readOnlyPath.matchAll(/<button([^>]*)>([\s\S]*?)<\/button>/g)];
    assert.equal(buttons.length, 5);
    assert.ok(buttons.every(button => button[1].includes('aria-disabled="true"')));
    const current = buttons.filter(button => button[1].includes('aria-current="step"'));
    assert.equal(current.length, 1);
    assert.equal(current[0][2].replace(/<[^>]*>/g, '').trim(), 'Qualify');
    assert.match(readOnlyPath, /<section[^>]*aria-label="Sales path"/);
    assert.doesNotMatch(readOnlyPath, /data-path-action|<dialog/);
    for (const current of ['Prospecting', 'No Such Stage']) {
      const mixed = [...seeded.map(s => ({ ...s, IsActive: true })), { ApiName: 'Prospecting', MasterLabel: 'Inactive', SortOrder: null, IsClosed: false, IsWon: false, IsActive: false }];
      const unknown = await render(Path, { stages: mixed, current, canEdit: true, busy: false });
      assert.doesNotMatch(unknown, /aria-current=/);
      assert.match(unknown, /data-path-action/);
      assert.doesNotMatch(unknown, />Inactive</);
      assert.equal([...unknown.matchAll(/<li /g)].length, 5);
      assert.match(await render(Dialog, { stages: mixed, busy: false }), /Closed Won/);
    }
    const readOnlyState = { object: 'Opportunity', id: '006000000000001AAA', stages: seeded, record: { Name: 'Read-only deal', StageName: 'Qualify' }, canEditStage: false, savingStage: false, description: { name: 'Opportunity', fields: [{ name: 'Name', nameField: true }], updateable: false, createable: false }, sections: [], related: [], stored: [], currency: 'USD' };
    const readOnlyView = await render({ render: () => h('main', [h(View, { state: readOnlyState })]) }, {});
    assert.match(readOnlyView, /<main>(?:<!--\[-->)?<dialog class="sc-modal full"[^>]*><header[^>]*><h2[^>]*data-modal-title[^>]*>Read-only deal(?:<!---->)?<\/h2>/);
    const labels = [{ value: 'start', label: 'Describe start' }, { value: 'won', label: 'Describe won' }];
    assert.match(await render(Path, { stages, current: 'start', canEdit: true, busy: false, labels }), /Describe start/);
    assert.match(await render(Path, { stages, current: 'won', canEdit: true, busy: false, labels }), /Describe won/);
    assert.match(await render(Dialog, { stages, busy: false, labels }), /Describe won/);
    const state = { object: 'Opportunity', id: '006000000000001AAA', stages, record: { StageName: 'start' }, canEditStage: false, savingStage: false,
      description: { name: 'Opportunity', fields: [], updateable: false }, sections: [], related: [], stored: [], currency: 'USD' };
    assert.match(await render(View, { state }), /Start label/);
    state.object = 'Account'; assert.doesNotMatch(await render(View, { state }), /Start label/);
    const related = { name: 'OpportunityHistories', label: 'Opportunity Histories', sobject: 'OpportunityHistory', field: 'OpportunityId', columns: [], description: { name: 'OpportunityHistory', fields: [], createable: false } };
    const html = await render(Related, { object: 'Opportunity', id: '006000000000001AAA', related, currency: 'USD' });
    assert.doesNotMatch(html, /\/new/);
    related.description.createable = true;
    assert.match(await render(Related, { object: 'Opportunity', id: '006000000000001AAA', related, currency: 'USD' }), /\/new/);
  } finally { await server.close(); }
});
test('Opportunities navigation targets the real object list', () => {
  const items = liveNavigation(navigation, [{ name: 'Opportunity', label: 'Opportunity', labelPlural: 'Opportunities', createable: true, queryable: true }]);
  const item = items.find(i => i.key === 'sales')!.children!.find(i => i.key === 'opportunities')!;
  assert.equal(item.state, 'live'); assert.equal(item.path, '/o/Opportunity');
});
test('stage saves PATCH only StageName, reload record and related lists, and reload after denial', async () => {
  const original = globalThis.fetch;
  const writes: unknown[] = []; let reads = 0; let deny = false; let stage = 'start';
  let waitForReload = false;
  let releaseReload!: () => void;
  let startedReload!: () => void;
  const reloadStarted = new Promise<void>(resolve => { startedReload = resolve; });
  const reloadGate = new Promise<void>(resolve => { releaseReload = resolve; });
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'test', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'PATCH') {
      writes.push(JSON.parse(String(init.body)));
      if (deny) return Response.json([{ errorCode: 'INSUFFICIENT_ACCESS_OR_READONLY' }], { status: 403 });
      stage = JSON.parse(String(init.body)).StageName; return new Response(null, { status: 204 });
    }
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [], relatedLists: [] }] });
    if (url.endsWith('/describe')) return Response.json({ name: 'Opportunity', updateable: true, fields: [{ name: 'StageName', updateable: true }] });
    if (url.includes('FROM OpportunityStage')) return Response.json({ records: stages });
    if (url.includes('FROM Organization')) return Response.json({ records: [] });
    if (url.endsWith('/storedFields')) return Response.json({ storedFields: [] });
    if (waitForReload) { waitForReload = false; startedReload(); await reloadGate; }
    reads++; return Response.json({ Id: '006000000000001AAA', StageName: stage });
  };
  try {
    await bootstrap(); const state = reactive(new RecordState()); await state.open('Opportunity', '006000000000001AAA');
    assert.equal(state.canEditStage, true); assert.deepEqual(state.stages, stages);
    const initialReload = state.reloadKey;
    const descriptionChanges: unknown[] = [];
    const stop = watch(() => state.description, value => descriptionChanges.push(value), { flush: 'sync' });
    assert.equal(await state.saveStage('next'), true); assert.ok(state.reloadKey > initialReload); assert.deepEqual(writes[0], { StageName: 'next' }); assert.equal(state.record.StageName, 'next');
    assert.ok(!descriptionChanges.includes(null), 'successful save must never clear describe');
    assert.equal(state.stageFocusTarget, 'next');
    state.stageError = 'INVALID_STAGE'; state.openStageDialog();
    assert.equal(state.stageError, ''); assert.equal(state.stageDialogOpen, true);
    state.stageDialogOpen = false;
    assert.equal(await state.saveStage('won'), true); assert.deepEqual(writes[1], { StageName: 'won' });
    assert.ok(!descriptionChanges.includes(null), 'closing must also preserve describe');
    assert.equal(state.stageFocusTarget, 'won'); stop();
    const before = reads; deny = true;
    assert.equal(await state.saveStage('lost'), false); assert.equal(state.stageError, 'record.editDenied'); assert.ok(reads > before); assert.equal(state.record.StageName, 'won');
    state.description!.fields[0]!.updateable = false; assert.equal(state.canEditStage, false);
    const count = writes.length; await state.saveStage('next'); assert.equal(writes.length, count);
    state.description!.fields[0]!.updateable = true;
    state.description!.updateable = false; assert.equal(state.canEditStage, false);
    state.description!.updateable = true;
    waitForReload = true;
    const pending = state.saveStage('lost'); await reloadStarted;
    await state.open('Account', '001000000000001AAA'); releaseReload(); await pending;
    assert.equal(state.object, 'Account'); assert.equal(state.stageError, '');
  } finally { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; }
});

test('denial remains localized on the record when refresh removes stage edit permission', async () => {
  const original = globalThis.fetch;
  const state = new RecordState();
  let revoked = false;
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'test', expiresIn: 300, user: { id: 'u' } });
    if (init?.method === 'PATCH') {
      revoked = true;
      return Response.json([{ errorCode: 'INSUFFICIENT_ACCESS_OR_READONLY' }], { status: 403 });
    }
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [], relatedLists: [] }] });
    if (url.endsWith('/describe')) return Response.json({ name: 'Opportunity', updateable: true, fields: [{ name: 'StageName', updateable: true }] });
    if (url.includes('FROM OpportunityStage')) return Response.json({ records: stages });
    if (url.includes('FROM Organization')) return Response.json({ records: [] });
    if (url.endsWith('/storedFields')) return Response.json({ storedFields: [] });
    // Describe is cached; model its permission changing while the denied record reloads.
    if (revoked) state.description!.fields[0]!.updateable = false;
    return Response.json({ Id: '006000000000001AAA', StageName: 'start' });
  };
  let server: Awaited<ReturnType<typeof createServer>> | undefined;
  try {
    await bootstrap(); await state.open('Opportunity', '006000000000001AAA');
    assert.equal(state.canEditStage, true); state.openStageDialog();
    assert.equal(state.stageDialogOpen, true);
    assert.equal(await state.saveStage('lost'), false);
    assert.equal(state.canEditStage, false);
    assert.equal(state.stageDialogOpen, false);
    assert.equal(stageErrorLocation(state.stageError, state.stageDialogOpen), 'record');
    assert.equal(state.stageError, 'record.editDenied');
    server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p38-t5-sales-path-denial-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
    const { default: View } = await server.ssrLoadModule('/src/records/RecordView.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: {} }] }); await router.push('/');
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      const app = createSSRApp({ render: () => h(View, { state }) }); app.use(router).use(i18n);
      const html = await renderToString(app);
      assert.ok(html.includes(messages['record.editDenied'].replaceAll("'", '&#39;')), code);
      assert.equal((html.match(/role="alert"/g) ?? []).length, 1);
      // Only the record modal and its unsaved-changes confirmation: no stage dialog.
      assert.equal((html.match(/<dialog/g) ?? []).length, 2);
      assert.doesNotMatch(html, /INSUFFICIENT_ACCESS_OR_READONLY|record.editDenied/);
    }
  } finally {
    await server?.close();
    globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original;
  }
});
