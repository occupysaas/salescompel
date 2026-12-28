// Setup → External Services, mounted against a fake request seam (no network): the routes, the list, the detail's
// closing rules, active switches and refusals, delete refused while a flow uses the registration, and the labels.
// The editors are in external-services-editors.test.ts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { createRouter, createMemoryHistory } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { fallbackLayers } from '../src/app/modal-layers.ts';
import { alerts, button, click, detail, escape, footer, label, marked, mountAt, openDialog, page, summary, title, assertLabelled } from './support/external-services-mount.ts';

test('the list, the detail and the editors have their own addresses; the detail is a full-page detail, the editors full-page forms', () => {
  const routes = appRoutes({ externalServices: { name: 'Page' }, externalServiceDetail: { name: 'Detail' }, externalServiceEditor: { name: 'Editor' }, httpCalloutEditor: { name: 'Callout' } });
  const router = createRouter({ history: createMemoryHistory(), routes });
  const at = (path: string) => { const r = router.resolve(path); return [r.meta, (r.matched.at(-1)!.components!.default as { name: string }).name, r.params]; };
  assert.deepEqual(at(page), [{}, 'Page', {}]);
  assert.deepEqual(at(`${page}/A%2FB`), [{ modal: 'full', kind: 'detail' }, 'Detail', { name: 'A/B' }]);
  const form = { modal: 'full', kind: 'form' };
  assert.deepEqual(at(`${page}/new-service`), [form, 'Editor', {}]);
  assert.deepEqual(at(`${page}/Pets/edit`), [form, 'Editor', { name: 'Pets' }]);
  assert.deepEqual(at('/setup/http-callouts/new'), [form, 'Callout', {}]);
  assert.deepEqual(at('/setup/http-callouts/Weather/edit'), [form, 'Callout', { name: 'Weather' }]);
  // Opened or reloaded at its own address, a detail or an editor lies over the External Services list.
  for (const path of [`${page}/Pets`, `${page}/new-service`, `${page}/Pets/edit`, '/setup/http-callouts/new', '/setup/http-callouts/Weather/edit']) {
    const r = router.resolve(path);
    assert.deepEqual(fallbackLayers({ path: r.path, params: r.params, query: r.query, meta: r.meta } as never), { page }, path);
  }
});

test('the list shows name, label, Named Credential, source version, active operation count and status, and links to each page', async ctx => {
  const m = await mountAt(ctx, 'ExternalServices', [page], { list: [summary('Zeta'), summary('Pets', { status: 'Incomplete', activeOperations: 3 })] });
  assert.deepEqual(m.calls.map(c => c.call), ['GET candidate/externalServices']);
  const rows = marked(m.root, 'data-service');
  assert.deepEqual(rows.map(r => r.props['data-service']), ['Zeta', 'Pets'], 'the server order');
  assert.deepEqual(m.root.find('thead')[0]!.find('th').map(label), ['setup.externalServices.name', 'setup.externalServices.label',
    'setup.externalServices.namedCredential', 'setup.externalServices.sourceVersion', 'setup.externalServices.activeOperations',
    'setup.externalServices.statusLabel', 'setup.externalServices.actions']);
  assert.deepEqual(rows[1]!.find('td').map(label), ['Pets label', 'Billing', '3.0.3', '3', 'setup.externalServices.status.Incomplete', 'setup.externalServices.delete']);
  assert.equal(rows[1]!.find('button')[0]!.props['aria-label'], 'setup.externalServices.deleteNamed', 'the delete button names its row');
  await click(m.link('Pets'));
  assert.equal(m.path(), `${page}/Pets`);
  await m.router.push(page);
  await click(m.link('setup.externalServices.newService'));
  assert.equal(m.path(), `${page}/new-service`);
  await m.router.push(page);
  await click(m.link('setup.externalServices.newCallout'));
  assert.equal(m.path(), '/setup/http-callouts/new');
});

test('an empty list says so', async ctx => {
  const empty = await mountAt(ctx, 'ExternalServices', [page], { list: [] });
  assert.ok(empty.root.findAll(el => el.props.role === 'status').map(label).includes('setup.externalServices.none'));
});

test('without Modify All Data the page shows the no-access text', async ctx => {
  const m = await mountAt(ctx, 'ExternalServices', [page], { refuse: (call, ApiError) => call === 'GET candidate/externalServices' ? new ApiError(403, 'INSUFFICIENT_ACCESS') : undefined });
  assert.deepEqual(alerts(m.root).map(a => a.replace('app.retry', '')), ['setup.externalServices.noAccess']);
  assert.equal(marked(m.root, 'data-service').length, 0);
});

test('a delete from the list asks first; a refusal while a flow uses it shows an alert and keeps the row', async ctx => {
  let refuse = true;
  const m = await mountAt(ctx, 'ExternalServices', [page], { list: [summary('Pets'), summary('Zeta')],
    refuse: (call, ApiError) => refuse && call.startsWith('DELETE') ? Object.assign(new ApiError(400, 'INVALID_FIELD'), { message: 'flow Order_Sync uses it' }) : undefined });
  await click(marked(m.root, 'data-service')[0]!.find('button')[0]!);
  const confirm = openDialog(m.root, 'setup.externalServices.deleteTitle')!;
  assert.equal(title(confirm), 'setup.externalServices.deleteTitle Pets');
  assert.equal(m.focused(), button(confirm, 'action.cancel'), 'the safe choice has focus');
  assert.deepEqual(m.writes(), [], 'nothing is sent before the answer');
  await click(footer(confirm, 'setup.externalServices.delete'));
  assert.deepEqual(alerts(confirm), ['setup.externalServices.inUse'], 'the refusal in our words, in the dialog');
  assert.equal(confirm.open, true);
  assert.deepEqual(marked(m.root, 'data-service').map(r => r.props['data-service']), ['Pets', 'Zeta'], 'the row stays');
  await click(footer(confirm, 'action.cancel'));
  assert.equal(confirm.open, false);
  refuse = false;
  await click(marked(m.root, 'data-service')[0]!.find('button')[0]!);
  await click(footer(confirm, 'setup.externalServices.delete'));
  assert.equal(confirm.open, false);
  assert.deepEqual(marked(m.root, 'data-service').map(r => r.props['data-service']), ['Zeta']);
  assert.deepEqual(m.writes().map(c => c.call), ['DELETE candidate/externalServices/Pets', 'DELETE candidate/externalServices/Pets']);
});

test('the detail closes only from its X, Escape or a footer action', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, `${page}/Pets`]);
  const d = m.editor;
  assert.deepEqual([d.open, title(d)], [true, 'setup.externalServices.detailTitle Pets']);
  await d.props.onClick?.({ target: d }); await m.flush();
  assert.deepEqual([d.open, m.path()], [true, `${page}/Pets`], 'the backdrop does not close it');
  await escape(d);
  assert.equal(m.path(), page, 'Escape closes it');
  await m.router.push(`${page}/Pets`);
  await click(d.find('button').find(b => b.props['aria-label'] === 'action.close')!);
  assert.equal(m.path(), page, 'the X closes it');
  await m.router.push(`${page}/Pets`);
  await click(footer(d, 'action.close'));
  assert.equal(m.path(), page, 'Close closes it');
});

test('the detail shows operations with inputs and outputs, the types, and warnings and notes at their pointers', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, `${page}/Pets`]);
  const d = m.editor;
  assert.deepEqual(marked(d, 'data-operation').map(o => o.props['data-operation']), ['listPets', 'addPet']);
  const inputs = marked(d, 'data-inputs')[0]!;
  assert.deepEqual(inputs.find('tbody')[0]!.find('tr')[0]!.children.map(label), ['limit', 'limit', 'query', 'Integer', 'setup.externalServices.no']);
  assert.deepEqual(marked(d, 'data-outputs')[0]!.find('tbody')[0]!.find('th').map(label), ['2XX']);
  assert.deepEqual(marked(d, 'data-type').map(x => x.props['data-type']), ['ExternalService__Pets_Pet']);
  const warnings = marked(d, 'data-issues').find(s => s.props['data-issues'] === 'warnings')!;
  assert.deepEqual(marked(warnings, 'data-pointer').map(label), ['/paths/~1pets/get/parameters/0']);
  const notes = marked(d, 'data-issues').find(s => s.props['data-issues'] === 'notes')!;
  assert.deepEqual(marked(notes, 'data-pointer').map(label), ['/components/schemas/Pet']);
  assert.deepEqual(marked(d, 'data-download').map(b => label(b)), ['setup.externalServices.downloadSource', 'setup.externalServices.downloadDocument']);
});

test('an active switch saves the operations at once; a refusal of the update rules shows an alert and the stored state', async ctx => {
  let refuse = false;
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, `${page}/Pets`], { refuse: (call, ApiError) => refuse && call.startsWith('PATCH')
    ? Object.assign(new ApiError(400, 'FIELD_INTEGRITY_EXCEPTION'), { message: 'operation listPets: an input was removed' }) : undefined });
  const d = m.editor;
  const switches = () => d.findAll(el => el.props.role === 'switch');
  assert.deepEqual(switches().map(s => s.props.checked), [true, false]);
  assert.equal(d.findAll(el => el.tag === 'label' && el.props.for === switches()[1]!.props.id).length, 1, 'each switch has its label');
  switches()[1]!.props.onChange({ target: { checked: true } }); await m.flush();
  assert.deepEqual(m.writes(), [{ call: 'PATCH candidate/externalServices/Pets', body: { operations: [{ name: 'listPets', active: true }, { name: 'addPet', active: true }] } }]);
  assert.deepEqual(switches().map(s => s.props.checked), [true, true]);
  refuse = true;
  switches()[0]!.props.onChange({ target: { checked: false } }); await m.flush();
  assert.ok(alerts(d).includes('operation listPets: an input was removed'), alerts(d).join());
  assert.deepEqual([switches().map(s => s.props.checked), d.open], [[true, true], true]);
});

test('Edit opens the matching editor over the detail; Delete there closes to the list', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, '/setup/external-services/Weather'], { details: [detail(), detail({ name: 'Weather', providerType: 'SchemaInferred' })] });
  await click(footer(m.editor, 'setup.externalServices.edit'));
  assert.equal(m.path(), '/setup/http-callouts/Weather/edit');
});

test('a delete from the detail closes to the list', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, `${page}/Pets`]);
  await click(footer(m.editor, 'setup.externalServices.delete'));
  const confirm = openDialog(m.root, 'setup.externalServices.deleteTitle')!;
  await click(footer(confirm, 'setup.externalServices.delete'));
  assert.deepEqual([m.writes().map(c => c.call), m.path()], [['DELETE candidate/externalServices/Pets'], page]);
});

test('an address naming no registration shows Page not found over the page', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, `${page}/Nope`]);
  assert.equal(title(m.editor), 'app.notFound');
  await click(footer(m.editor, 'action.close'));
  assert.equal(m.path(), page);
});

test('the detail’s switches are labelled and every button has a name', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceDetail', [page, `${page}/Pets`]);
  assertLabelled(m.root, 2);
});
