// Setup → External Services without a renderer: the client's paths and bodies, the forms, the media type binding,
// the places an override may name, the list state and the catalogs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { ApiError } from '../src/api.ts';
import { bootstrap, endSession } from '../src/session.ts';
import {
  ServiceListState, bindingMap, bindingText, calloutBody, calloutForm, calloutServiceBody, deleteFailure, editPath, externalServicesApi,
  issueRows, overridePlaces, samplePlaces, serviceBody, serviceFailure, serviceForm, valueLabel, type ServiceDetail, type ServiceSummary,
} from '../src/setup/external-services-api.ts';

const t = (key: string, values?: Record<string, string | number>) => values ? `${key} ${JSON.stringify(values)}` : key;
const detail = (over: Partial<ServiceDetail> = {}): ServiceDetail => ({
  name: 'Weather', label: 'Get Forecast', description: '', namedCredential: 'Billing', status: 'Complete', providerType: 'SchemaInferred',
  systemVersion: 9, sourceVersion: '3.2.0', sourceFormat: 'json', activeOperations: 1, serviceBinding: null, revision: 1,
  operations: [{ name: 'Getx20Forecast', label: 'Get Forecast', method: 'get', path: '/forecast/{day}', active: true, outputs: [], inputs: [
    { name: 'day', flowName: 'day', in: 'path', type: 'String', required: true },
    { name: 'city', flowName: 'city', in: 'query', type: 'String', required: true },
    { name: 'units', flowName: 'units', in: 'query', type: 'Integer', required: false },
  ] }], types: [], notes: [], warnings: [], ...over,
});
const summary = (name: string): ServiceSummary => ({
  name, label: name, description: '', namedCredential: 'Billing', status: 'Complete', providerType: 'Custom', systemVersion: 9,
  sourceVersion: '3.0.3', sourceFormat: 'yaml', operations: 2, activeOperations: 1,
});

test('the client sends each call to its path, with names encoded, and downloads through the token seam', async () => {
  const seen: string[] = [], blobs: string[] = [];
  const api = externalServicesApi(async (path, method = 'GET', data) => {
    seen.push(`${method} ${path}${data === undefined ? '' : ' ' + JSON.stringify(data)}`);
    return path === 'candidate/namedCredentials' ? [{ name: 'Billing' }, { name: 'Pets' }] : {};
  }, async path => { blobs.push(path); return new Blob(['{}']); });
  await api.list(); await api.get('A/B'); await api.create({ name: 'N' }); await api.update('N 1', { label: 'L' }); await api.remove('N?x');
  await api.validate({ name: 'N' }); await api.infer('W', { label: 'L', method: 'GET', path: '/', query: [], responseSample: '{}' });
  assert.deepEqual(await api.namedCredentials(), ['Billing', 'Pets']);
  await api.download('N#1', 'source'); await api.download('N', 'document');
  assert.deepEqual(seen, [
    'GET candidate/externalServices', 'GET candidate/externalServices/A%2FB', 'POST candidate/externalServices {"name":"N"}',
    'PATCH candidate/externalServices/N%201 {"label":"L"}', 'DELETE candidate/externalServices/N%3Fx',
    'POST candidate/externalServices/validate {"name":"N"}',
    'POST candidate/externalServices/httpCallout/infer {"name":"W","httpCallout":{"label":"L","method":"GET","path":"/","query":[],"responseSample":"{}"}}',
    'GET candidate/namedCredentials',
  ]);
  assert.deepEqual(blobs, ['candidate/externalServices/N%231/source', 'candidate/externalServices/N/document']);
});

test('a media type map is sent as serviceBinding JSON; an unchosen type is left out', () => {
  assert.equal(bindingText({ 'application/vnd.pets+json': 'application/json', 'text/csv': '' }),
    '{"compatibleMediaTypes":{"application/vnd.pets+json":"application/json"}}');
  assert.equal(bindingText({ 'text/csv': '' }), '');
  assert.deepEqual(bindingMap('{"compatibleMediaTypes":{"text/csv":"text/plain","x":1}}'), { 'text/csv': 'text/plain' });
  assert.deepEqual([bindingMap(null), bindingMap('not json'), bindingMap('{"other":{}}')], [{}, {}, {}]);
});

test('a service body: the name on create and validate only, the schema when given, the binding and the picked operations', () => {
  const form = { ...serviceForm(), name: ' Pets ', label: 'Pets', namedCredential: 'Billing', schema: 'openapi: 3.0.3', binding: { 'text/csv': 'text/plain' } };
  const operations = [{ name: 'listPets', active: true }, { name: 'addPet', active: false }];
  assert.deepEqual(serviceBody(form, { create: true, operations }), {
    name: 'Pets', label: 'Pets', description: '', namedCredential: 'Billing', schema: 'openapi: 3.0.3',
    serviceBinding: '{"compatibleMediaTypes":{"text/csv":"text/plain"}}', operations,
  });
  const stored = serviceForm(detail({ name: 'Pets', providerType: 'Custom', serviceBinding: '{"compatibleMediaTypes":{"text/csv":"text/plain"}}' }));
  assert.deepEqual([stored.schema, stored.binding], ['', { 'text/csv': 'text/plain' }], 'the stored document is not loaded; the binding is');
  const edit = serviceBody({ ...stored, binding: {} }, { create: false, storedBinding: true });
  assert.deepEqual(edit, { label: 'Get Forecast', description: '', namedCredential: 'Billing', serviceBinding: '' }, 'no name, no schema, the binding dropped');
  assert.equal(serviceBody(stored, { create: false, validate: true }).name, 'Pets', 'validate previews the stored registration');
  assert.equal('serviceBinding' in serviceBody({ ...form, binding: {} }, { create: true }), false);
});

test('the places of a sample are JSON pointers of its scalars, through the first element of an array, and hold no value', () => {
  const sample = '{"temp":21.5,"a/b":"secret-value","t~x":null,"items":[{"wind":3},{"gust":9}],"tags":["x"],"empty":[],"deep":{"ok":true}}';
  const places = samplePlaces('response', sample);
  assert.deepEqual(places, ['response/temp', 'response/a~1b', 'response/t~0x', 'response/items/0/wind', 'response/tags/0', 'response/deep/ok']);
  assert.ok(!places.join().includes('secret-value'));
  assert.deepEqual(samplePlaces('response', '42'), ['response'], 'a body that is one scalar is the place itself');
  assert.deepEqual(samplePlaces('request', '{'), [], 'not JSON, no places');
});

test('an HTTP Callout body: the request sample only for a method with a body, and only overrides of places that exist', () => {
  const form = { ...calloutForm(), name: 'Weather', label: 'Get Forecast', namedCredential: 'Billing', method: 'GET', path: '/forecast',
    requestSample: '{"city":"x"}', responseSample: '{"temp":1}', overrides: { 'response/temp': 'Double', 'response/gone': 'String', 'request/city': 'Integer', 'response/x': '' } };
  assert.deepEqual(overridePlaces(form), ['response/temp']);
  assert.deepEqual(calloutBody(form), { label: 'Get Forecast', method: 'GET', path: '/forecast', query: [], responseSample: '{"temp":1}', overrides: { 'response/temp': 'Double' } });
  const post = calloutBody({ ...form, method: 'POST' });
  assert.deepEqual([post.requestSample, post.overrides], ['{"city":"x"}', { 'response/temp': 'Double', 'request/city': 'Integer' }]);
  assert.equal('overrides' in calloutBody({ ...form, overrides: {} }), false);
  assert.deepEqual(calloutServiceBody(form, true).name, 'Weather');
  assert.deepEqual(Object.keys(calloutServiceBody(form, false)), ['label', 'namedCredential', 'httpCallout'], 'an edit sends no name');
});

test('a stored HTTP Callout fills the form from its operation; the samples start empty', () => {
  const form = calloutForm(detail());
  assert.deepEqual([form.name, form.label, form.namedCredential, form.method, form.path, form.requestSample, form.responseSample],
    ['Weather', 'Get Forecast', 'Billing', 'GET', '/forecast/{day}', '', '']);
  assert.deepEqual(form.query.map(q => [q.name, q.type, q.required]), [['city', 'String', true], ['units', 'Integer', false]], 'query inputs only');
  assert.equal(form.actionLabel, '', 'the action label is the registration label');
  assert.equal(calloutBody({ ...form, label: 'Renamed' }).label, 'Renamed');
  const deployed = calloutForm(detail({ label: 'Weather Service' }));
  assert.equal(deployed.label, 'Weather Service');
  assert.equal(calloutServiceBody({ ...deployed, label: 'Renamed' }, false).httpCallout?.label, 'Get Forecast', 'a deployed action label is kept');
  assert.equal(editPath(detail()), '/setup/http-callouts/Weather/edit');
  assert.equal(editPath(detail({ name: 'Pet Store', providerType: 'Custom' })), '/setup/external-services/Pet%20Store/edit');
});

test('the list keeps the server order; a 403 names the permission and removes the rows; a refused delete says a flow uses it', async () => {
  let fail = false;
  const state = new ServiceListState({ ...externalServicesApi(async () => []), list: async () => {
    if (fail) throw new ApiError(403, 'INSUFFICIENT_ACCESS'); return [summary('Zeta'), summary('Alpha')];
  } }, t);
  await state.load();
  assert.deepEqual(state.rows.map(r => r.name), ['Zeta', 'Alpha']);
  fail = true;
  await state.load(true);
  assert.deepEqual([state.rows, state.error, state.loading], [[], 'setup.externalServices.noAccess', false]);
  assert.equal(serviceFailure(new ApiError(403, 'INSUFFICIENT_ACCESS'), t), 'setup.externalServices.noAccess');
  assert.equal(deleteFailure(new ApiError(400, 'INVALID_FIELD'), t, 'Pets'), 'setup.externalServices.inUse {"name":"Pets"}');
  assert.equal(deleteFailure(new ApiError(403, 'INSUFFICIENT_ACCESS'), t, 'Pets'), 'setup.externalServices.noAccess');
});

test('issues and notes become rows of code, pointer and text; known values are put in words', () => {
  assert.deepEqual(issueRows([{ code: 'media-type', pointer: '/paths/~1a', message: 'm' }, { code: 'w', pointer: '', text: 'x' }]),
    [{ code: 'media-type', pointer: '/paths/~1a', text: 'm' }, { code: 'w', pointer: '', text: 'x' }]);
  assert.equal(valueLabel(t, 'status', 'Incomplete'), 'setup.externalServices.status.Incomplete');
  assert.equal(valueLabel(t, 'provider', 'SchemaInferred'), 'setup.externalServices.provider.SchemaInferred');
  assert.equal(valueLabel(t, 'provider', 'Other'), 'Other');
});

test('every setup.externalServices key the pages use is in all five catalogs, and Hebrew has its own words', async () => {
  const read = async (path: string) => readFile(new URL(path, import.meta.url), 'utf8');
  const sources = await Promise.all(['ExternalServices.vue', 'ExternalServiceDetail.vue', 'ExternalServiceEditor.vue', 'HttpCalloutEditor.vue',
    'ServiceIssues.vue', 'ServiceDeleteModal.vue', 'external-services-api.ts', 'SetupHome.vue'].map(file => read(`../src/setup/${file}`)));
  const used = new Set(sources.flatMap(source => [...source.matchAll(/'(setup\.externalServices\.[A-Za-z]+(?:\.[A-Za-z]+)?)'/g)].map(m => m[1]!)));
  for (const key of ['status.Complete', 'status.Incomplete', 'provider.Custom', 'provider.SchemaInferred', 'provider.Standard']) used.add(`setup.externalServices.${key}`);
  assert.ok(used.size > 70, `found ${used.size} keys`);
  const catalog = async (code: string): Promise<Record<string, string>> => JSON.parse(await read(`../../locales/messages/${code}.json`));
  const english = await catalog('en_US'), hebrew = await catalog('iw');
  const keys = new Set([...used, ...Object.keys(english).filter(k => k.startsWith('setup.externalServices.'))]);
  for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
    const messages = await catalog(code);
    for (const key of keys) assert.ok(typeof messages[key] === 'string' && messages[key]!.trim() !== '', `${code}: ${key}`);
    const own = Object.keys(messages).filter(k => k.startsWith('setup.externalServices.'));
    assert.deepEqual(own.filter(k => !keys.has(k)), [], `${code}: no key the pages don't use`);
    for (const key of own) assert.ok(!own.some(other => other.startsWith(`${key}.`)), `${code}: ${key} is a message and a group`);
  }
  for (const key of keys) assert.notEqual(hebrew[key], english[key], `iw: ${key}`);
});

test('the server’s own words for a refused write reach the page through the real client', async ctx => {
  const message = 'Operation getPets is used by flow Nightly and cannot be deactivated.';
  ctx.mock.method(globalThis, 'fetch', async (path: string) => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } })
    : Response.json([{ errorCode: 'INVALID_FIELD', message }], { status: 400 }));
  ctx.after(() => endSession());
  await bootstrap();
  await assert.rejects(externalServicesApi().update('Pets', { operations: [{ name: 'getPets', active: false }] }),
    (e: ApiError) => e.status === 400 && e.code === 'INVALID_FIELD' && e.message === message);
});
