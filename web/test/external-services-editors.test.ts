// The New and Edit External Service and HTTP Callout editors, mounted against a fake request seam (no network): the
// closing rules, the media type mapping step only when the document needs one, errors and warnings at their pointers,
// the operation picker, the inferred type preview with an override, and the labels.
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  assertLabelled, button, choose, click, detail, escape, field, footer, label, marked, mountAt, page, submit, type, validation,
} from './support/external-services-mount.ts';
import type { ServiceInference } from '../src/setup/external-services-api.ts';

const pets = 'openapi: 3.0.3\ninfo: {title: Pets, version: "1"}\npaths: {}';
const fill = async (d: Parameters<typeof field>[0]) => {
  await type(field(d, '-name'), 'Pets'); await type(field(d, '-label'), 'Pets'); await choose(field(d, '-named'), 'Billing');
  await type(field(d, '-schema'), pets);
};
const validate = (d: Parameters<typeof field>[0]) => click(marked(d, 'data-validate')[0]!);
const issues = (d: Parameters<typeof field>[0], kind: string) => marked(d, 'data-issues').find(s => s.props['data-issues'] === kind);

test('an editor closes only from its X, Escape or a footer action, and asks first with unsaved changes', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceEditor', [page, `${page}/Pets/edit`]);
  const d = m.editor;
  assert.equal(d.open, true);
  assert.deepEqual([field(d, '-name').props.value, field(d, '-name').props.readonly, field(d, '-schema').props.value], ['Pets', true, ''], 'the name is read-only; the document is not loaded');
  await d.props.onClick?.({ target: d }); await m.flush();
  assert.deepEqual([d.open, m.path()], [true, `${page}/Pets/edit`], 'the backdrop does not close it');
  await escape(d);
  assert.equal(m.path(), page, 'Escape closes it');
  await m.router.push(`${page}/Pets/edit`);
  await click(d.find('button').find(b => b.props['aria-label'] === 'action.close')!);
  assert.equal(m.path(), page, 'the X closes it');
  await m.router.push(`${page}/Pets/edit`);
  await click(footer(d, 'action.cancel'));
  assert.equal(m.path(), page, 'Cancel closes it');
  await m.router.push(`${page}/Pets/edit`);
  await type(field(d, '-label'), 'Changed');
  await escape(d);
  const leave = m.root.find('dialog').find(x => x.open && x !== d)!;
  assert.ok(leave, 'Escape with unsaved changes asks first');
  await click(button(leave, 'form.keepEditing'));
  assert.equal(m.path(), `${page}/Pets/edit`);
  assert.deepEqual(m.writes(), [], 'nothing was saved');
});

test('the mapping step is absent while the document needs none; Save waits for a valid answer about the current form', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceEditor', [page, `${page}/new-service`]);
  const d = m.editor;
  assert.equal(marked(d, 'data-media-step').length, 0);
  assert.equal(footer(d, 'action.save').props.disabled, true, 'nothing validated yet');
  await fill(d);
  await validate(d);
  assert.equal(marked(d, 'data-media-step').length, 0, 'an answer with no media types shows no mapping step');
  assert.equal(m.calls.find(c => c.call.endsWith('/validate'))!.body.name, 'Pets');
  assert.equal(footer(d, 'action.save').props.disabled, false);
  await type(field(d, '-description'), 'Changed after validating');
  assert.equal(footer(d, 'action.save').props.disabled, true, 'an edit makes the answer stale');
  assert.equal(marked(d, 'data-operation-picker').length, 0);
});

test('a document that needs a media type mapping shows the step; errors point at their place; the choice is sent as serviceBinding', async ctx => {
  const pointer = '/paths/~1pets/post/requestBody/content/application~1vnd.pets+json';
  const m = await mountAt(ctx, 'ExternalServiceEditor', [page, `${page}/new-service`], { validate: (_, n) => n === 0
    ? validation({ valid: false, operations: [], mediaTypes: ['application/vnd.pets+json'], errors: [{ code: 'media-type', pointer, message: `media-type at ${pointer} of the schema` }] })
    : validation({ warnings: [{ code: 'header-ignored', pointer: '/paths/~1pets/get/parameters/0', text: 'a reserved header parameter is ignored' }] }) });
  const d = m.editor;
  await fill(d);
  await validate(d);
  const errors = issues(d, 'errors')!;
  assert.equal(errors.props.role, 'alert');
  assert.deepEqual(marked(errors, 'data-pointer').map(label), [pointer]);
  assert.ok(!label(errors).includes(pets), 'no document text in an error');
  assert.equal(marked(d, 'data-media-step').length, 1, 'the step appears when the answer lists media types');
  assert.equal(marked(d, 'data-operation-picker').length, 0, 'no picker while the document is not valid');
  assert.equal(footer(d, 'action.save').props.disabled, true);
  const media = field(d, '-media0');
  assert.deepEqual(media.find('option').map(o => o.props.value), ['', 'application/json', 'application/x-www-form-urlencoded', 'text/plain']);
  await choose(media, 'application/json');
  await validate(d);
  const sent = m.calls.filter(c => c.call.endsWith('/validate'))[1]!.body;
  assert.equal(sent.serviceBinding, '{"compatibleMediaTypes":{"application/vnd.pets+json":"application/json"}}');
  assert.deepEqual(marked(issues(d, 'warnings')!, 'data-pointer').map(label), ['/paths/~1pets/get/parameters/0']);
  assert.equal(marked(d, 'data-media-step').length, 1, 'the chosen mapping stays on screen');
  assert.equal(issues(d, 'errors'), undefined);
  // The operation picker: both start active on a new registration; addPet is left out.
  const picker = marked(d, 'data-operation-picker')[0]!;
  assert.deepEqual(picker.find('input').map(i => i.props.checked), [true, true]);
  picker.find('input')[1]!.props.onChange({ target: { checked: false } }); await m.flush();
  await submit(d);
  assert.deepEqual(m.writes(), [{ call: 'POST candidate/externalServices', body: {
    name: 'Pets', label: 'Pets', description: '', namedCredential: 'Billing', schema: pets,
    serviceBinding: '{"compatibleMediaTypes":{"application/vnd.pets+json":"application/json"}}',
    operations: [{ name: 'listPets', active: true }, { name: 'addPet', active: false }],
  } }]);
  assert.equal(m.path(), page, 'a save closes to the page');
});

test('an edit keeps the stored document and the stored active flags, and sends no name', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceEditor', [page, `${page}/Pets/edit`], { validate: () => validation({ operations: detail().operations }) });
  const d = m.editor;
  await type(field(d, '-label'), 'Pet store v2');
  await validate(d);
  assert.deepEqual(marked(d, 'data-operation-picker')[0]!.find('input').map(i => i.props.checked), [true, false], 'as stored');
  await submit(d);
  assert.deepEqual(m.writes(), [{ call: 'PATCH candidate/externalServices/Pets', body: {
    label: 'Pet store v2', description: '', namedCredential: 'Billing', operations: [{ name: 'listPets', active: true }, { name: 'addPet', active: false }],
  } }]);
});

test('a refused save keeps the editor open with the reason', async ctx => {
  const m = await mountAt(ctx, 'ExternalServiceEditor', [page, `${page}/new-service`], { refuse: (call, ApiError) => call === 'POST candidate/externalServices'
    ? Object.assign(new ApiError(400, 'DUPLICATE_VALUE'), { message: 'An External Service named Pets already exists.' }) : undefined });
  await fill(m.editor);
  await validate(m.editor);
  await submit(m.editor);
  assert.deepEqual([m.editor.open, m.path()], [true, `${page}/new-service`]);
  assert.ok(m.editor.findAll(el => el.props.role === 'alert').map(label).includes('An External Service named Pets already exists.'));
});

const inference = (): ServiceInference => ({ valid: true, errors: [], document: '{}', operations: [], types: [
  { name: 'ExternalService__Weather_Getx20Forecast_OUT_2XX', fields: [{ name: 'temp', flowName: 'temp', type: 'Integer', required: false }], mapType: null },
] });

test('Infer shows the inferred types; a changed value type goes into overrides; the request sample only for a method with a body', async ctx => {
  const m = await mountAt(ctx, 'HttpCalloutEditor', [page, '/setup/http-callouts/new'], { infer: inference });
  const d = m.editor;
  await type(field(d, '-name'), 'Weather'); await type(field(d, '-label'), 'Get Forecast'); await choose(field(d, '-named'), 'Billing');
  await choose(field(d, '-method'), 'POST'); await type(field(d, '-path'), '/forecast');
  await click(button(d, 'setup.externalServices.addQuery'));
  await type(marked(d, 'data-query')[0]!.find('input')[0]!, 'city');
  await type(field(d, '-request'), '{"city":"x"}');
  await type(field(d, '-response'), '{"temp":1,"items":[{"wind":2}]}');
  assert.deepEqual(marked(d, 'data-place').map(s => s.props['data-place']), ['request/city', 'response/temp', 'response/items/0/wind']);
  await click(marked(d, 'data-infer')[0]!);
  const sent = m.calls.find(c => c.call === 'POST candidate/externalServices/httpCallout/infer')!.body;
  assert.deepEqual(sent, { name: 'Weather', httpCallout: { label: 'Get Forecast', method: 'POST', path: '/forecast',
    query: [{ name: 'city', type: 'String', required: false }], requestSample: '{"city":"x"}', responseSample: '{"temp":1,"items":[{"wind":2}]}' } });
  const preview = marked(d, 'data-preview')[0]!;
  assert.deepEqual(marked(preview, 'data-type').map(x => x.props['data-type']), ['ExternalService__Weather_Getx20Forecast_OUT_2XX']);
  assert.deepEqual(preview.find('tbody')[0]!.find('tr')[0]!.children.map(label), ['temp', 'Integer']);
  await choose(marked(d, 'data-place').find(s => s.props['data-place'] === 'response/temp')!, 'Double');
  assert.equal(marked(d, 'data-preview').length, 0, 'the preview is stale after a change');
  await submit(d);
  assert.deepEqual(m.writes(), [{ call: 'POST candidate/externalServices', body: { name: 'Weather', label: 'Get Forecast', namedCredential: 'Billing', httpCallout: {
    label: 'Get Forecast', method: 'POST', path: '/forecast', query: [{ name: 'city', type: 'String', required: false }],
    requestSample: '{"city":"x"}', responseSample: '{"temp":1,"items":[{"wind":2}]}', overrides: { 'response/temp': 'Double' } } } }]);
  await m.router.push('/setup/http-callouts/new');
  await choose(field(d, '-method'), 'GET');
  assert.equal(d.findAll(el => String(el.props.id ?? '').endsWith('-request')).length, 0, 'GET takes no request sample');
  assert.deepEqual(marked(d, 'data-place').map(s => s.props['data-place']), ['response/temp', 'response/items/0/wind']);
});

test('an inference refusal shows its pointer and no sample text', async ctx => {
  const m = await mountAt(ctx, 'HttpCalloutEditor', [page, '/setup/http-callouts/new'], { infer: () => ({ valid: false, document: null, operations: [], types: [],
    errors: [{ code: 'mixed-array', pointer: 'response/items', message: 'mixed-array at response/items' }] }) });
  await type(field(m.editor, '-response'), '{"items":[1,"marker-sample-value"]}');
  await click(marked(m.editor, 'data-infer')[0]!);
  const errors = marked(m.editor, 'data-issues')[0]!;
  assert.deepEqual([errors.props.role, marked(errors, 'data-pointer').map(label)], ['alert', ['response/items']]);
  assert.ok(!label(errors).includes('marker-sample-value'));
  assert.equal(marked(m.editor, 'data-preview').length, 0);
});

test('Edit HTTP Callout starts from the stored method, path and query parameters, and sends no name', async ctx => {
  const stored = detail({ name: 'Weather', label: 'Get Forecast', providerType: 'SchemaInferred', operations: [{ name: 'Getx20Forecast', label: 'Get Forecast', method: 'GET', path: '/forecast', active: true,
    inputs: [{ name: 'city', flowName: 'city', in: 'query', type: 'String', required: true }], outputs: [] }] });
  const m = await mountAt(ctx, 'HttpCalloutEditor', [page, '/setup/http-callouts/Weather/edit'], { details: [stored] });
  const d = m.editor;
  assert.deepEqual([field(d, '-name').props.readonly, field(d, '-label').props.value, field(d, '-method').props.value, field(d, '-path').props.value],
    [true, 'Get Forecast', 'GET', '/forecast']);
  assert.deepEqual(marked(d, 'data-query').map(r => [r.find('input')[0]!.props.value, r.find('select')[0]!.props.value, r.find('input')[1]!.props.checked]), [['city', 'String', true]]);
  await type(field(d, '-response'), '{"temp":1}');
  await submit(d);
  assert.deepEqual(m.writes().map(c => [c.call, 'name' in c.body, c.body.httpCallout.query]), [['PATCH candidate/externalServices/Weather', false, [{ name: 'city', type: 'String', required: true }]]]);
});

test('every field of both editors has its own label and every button a name', async ctx => {
  const service = await mountAt(ctx, 'ExternalServiceEditor', [page, `${page}/new-service`], { validate: () => validation({ valid: false, mediaTypes: ['text/csv'], operations: [] }) });
  await fill(service.editor);
  await validate(service.editor);
  assertLabelled(service.root, 6);
});

test('every field of the HTTP Callout editor has its own label and every button a name', async ctx => {
  const callout = await mountAt(ctx, 'HttpCalloutEditor', [page, '/setup/http-callouts/new'], { infer: inference });
  await choose(field(callout.editor, '-method'), 'PATCH');
  await click(button(callout.editor, 'setup.externalServices.addQuery'));
  await type(field(callout.editor, '-response'), '{"a":1}');
  assertLabelled(callout.root, 10);
  assert.equal(button(callout.editor, 'setup.externalServices.remove').props['aria-label'], 'setup.externalServices.removeQueryNamed');
});
