// Setup → Named Credentials without a renderer: the client's paths and bodies, the forms, the secret names and
// the catalogs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { ApiError } from '../src/api.ts';
import {
  CredentialListState, credentialFailure, credentialsApi, externalForm, externalInput, fixedSecretNames, namedForm, namedInput,
  droppedWithSecrets, passwordCleared, secretRows, secretsCleared, valueLabel, type ExternalCredential, type NamedCredential,
} from '../src/setup/credentials-api.ts';

const t = (key: string, values?: Record<string, string | number>) => values ? `${key} ${JSON.stringify(values)}` : key;
const named = (over: Partial<NamedCredential> = {}): NamedCredential => ({
  name: 'Billing', label: 'Billing', description: '', kind: 'SecuredEndpoint', calloutStatus: 'Enabled', generateAuthorizationHeader: true,
  allowMergeFieldsInHeader: false, allowMergeFieldsInBody: false, url: 'https://billing.example.com/v1', externalCredential: 'BillingAuth',
  headers: [{ name: 'X-Tenant', value: 'demo', sequence: 1 }], principalType: '', protocol: '', username: '', revision: 3, secrets: [], ...over,
});
const legacy = (over: Partial<NamedCredential> = {}) => named({
  name: 'Old', kind: 'Legacy', externalCredential: '', headers: [], principalType: 'NamedUser', protocol: 'Password', username: 'svc',
  secrets: [{ name: 'Password', set: true }], ...over,
});
const external = (over: Partial<ExternalCredential> = {}): ExternalCredential => ({
  name: 'BillingAuth', label: 'Billing auth', description: '', protocol: 'Basic',
  parameters: [{ type: 'AuthParameter', name: 'Region', value: 'eu', sequence: null }],
  principals: [{ name: 'Main', sequence: 1, permissionSet: 'Billing_Users', secrets: [{ name: 'Username', set: true }] }],
  revision: 2, usedBy: ['Billing'], ...over,
});

test('the client sends each call to its path, with names encoded and secrets only in the body', async () => {
  const seen: string[] = [];
  const api = credentialsApi(async (path, method = 'GET', data) => { seen.push(`${method} ${path}${data === undefined ? '' : ' ' + JSON.stringify(data)}`); return {}; });
  await api.listNamed(); await api.getNamed('A/B'); await api.createNamed({ name: 'N' }); await api.updateNamed('N 1', { label: 'L' });
  await api.deleteNamed('N?x'); await api.setNamedSecrets('N#1', { Password: 'marker-value' });
  await api.listExternal(); await api.getExternal('E'); await api.createExternal({ name: 'E' }); await api.updateExternal('E', { label: 'L' });
  await api.deleteExternal('E'); await api.setPrincipalSecrets('E/1', 'P 2', { ClientSecret: null });
  assert.deepEqual(seen, [
    'GET candidate/namedCredentials', 'GET candidate/namedCredentials/A%2FB', 'POST candidate/namedCredentials {"name":"N"}',
    'PATCH candidate/namedCredentials/N%201 {"label":"L"}', 'DELETE candidate/namedCredentials/N%3Fx',
    'PATCH candidate/namedCredentials/N%231/secrets {"Password":"marker-value"}',
    'GET candidate/externalCredentials', 'GET candidate/externalCredentials/E', 'POST candidate/externalCredentials {"name":"E"}',
    'PATCH candidate/externalCredentials/E {"label":"L"}', 'DELETE candidate/externalCredentials/E',
    'PATCH candidate/externalCredentials/E%2F1/principals/P%202/secrets {"ClientSecret":null}',
  ]);
});

test('a Named Credential body holds the fields of its kind, the name only on create, and never confirmProtocolChange', () => {
  const secured = namedInput(namedForm(named()), false);
  assert.deepEqual(secured, {
    label: 'Billing', description: '', kind: 'SecuredEndpoint', calloutStatus: 'Enabled', generateAuthorizationHeader: true,
    allowMergeFieldsInHeader: false, allowMergeFieldsInBody: false, url: 'https://billing.example.com/v1', externalCredential: 'BillingAuth',
    headers: [{ name: 'X-Tenant', value: 'demo', sequence: 1 }],
  });
  const old = namedInput(namedForm(legacy()), true);
  assert.deepEqual(old, {
    name: 'Old', label: 'Billing', description: '', kind: 'Legacy', calloutStatus: 'Enabled', generateAuthorizationHeader: true,
    allowMergeFieldsInHeader: false, allowMergeFieldsInBody: false, url: 'https://billing.example.com/v1', principalType: 'NamedUser', protocol: 'Password', username: 'svc',
  });
  const blank = namedForm();
  assert.deepEqual([blank.kind, blank.calloutStatus, blank.generateAuthorizationHeader, blank.principalType, blank.protocol],
    ['SecuredEndpoint', 'Enabled', true, 'Anonymous', 'NoAuthentication']);
  blank.headers.push({ key: 1, name: 'X-A', value: 'a', sequence: '' });
  assert.deepEqual(namedInput(blank, true).headers, [{ name: 'X-A', value: 'a' }], 'an empty sequence is left out');
  for (const body of [secured, old, namedInput(blank, true)]) assert.equal('confirmProtocolChange' in body, false);
});

test('leaving Legacy Password clears the password; any other change does not', () => {
  const stored = legacy();
  const form = namedForm(stored);
  assert.equal(passwordCleared(stored, form), false);
  assert.equal(passwordCleared(stored, { ...form, protocol: 'NoAuthentication' }), true);
  assert.equal(passwordCleared(stored, { ...form, kind: 'SecuredEndpoint' }), true);
  assert.equal(passwordCleared(stored, { ...form, label: 'New label', username: 'other' }), false);
  assert.equal(passwordCleared(legacy({ protocol: 'NoAuthentication' }), { ...form, protocol: 'NoAuthentication' }), false);
  assert.equal(passwordCleared(null, { ...form, protocol: 'NoAuthentication' }), false, 'a new credential has nothing to clear');
});

test('an External Credential body keeps its rows, and only a stored protocol that changes clears secrets', () => {
  const stored = external();
  const form = externalForm(stored);
  assert.deepEqual(externalInput(form, false), {
    label: 'Billing auth', description: '', protocol: 'Basic', parameters: [{ type: 'AuthParameter', name: 'Region', value: 'eu' }],
    principals: [{ name: 'Main', sequence: 1, permissionSet: 'Billing_Users' }],
  });
  assert.equal(externalInput(form, true).name, 'BillingAuth');
  assert.equal(secretsCleared(stored, form), false);
  assert.equal(secretsCleared(stored, { ...form, protocol: 'Oauth' }), true);
  assert.equal(secretsCleared(null, { ...form, protocol: 'Oauth' }), false);
  assert.equal('confirmProtocolChange' in externalInput({ ...form, protocol: 'Oauth' }, false), false);
});

test('only a dropped stored principal with a secret set needs the confirmation; a kept name in other case is not dropped', () => {
  const stored = external({ principals: [
    { name: 'Main', sequence: 1, permissionSet: '', secrets: [{ name: 'Username', set: true }] },
    { name: 'Empty', sequence: 2, permissionSet: '', secrets: [{ name: 'Password', set: false }] },
  ] });
  const form = externalForm(stored);
  assert.deepEqual(droppedWithSecrets(stored, form), []);
  assert.deepEqual(droppedWithSecrets(stored, { ...form, principals: [] }), ['Main']);
  assert.deepEqual(droppedWithSecrets(stored, { ...form, principals: form.principals.map(p => ({ ...p, name: p.name.toUpperCase() })) }), []);
  assert.deepEqual(droppedWithSecrets(stored, { ...form, principals: form.principals.filter(p => p.name === 'Main') }), []);
  assert.deepEqual(droppedWithSecrets(null, { ...form, principals: [] }), [], 'a new credential has nothing to clear');
  const accented = external({ principals: [{ name: 'Äpfel', sequence: 1, permissionSet: '', secrets: [{ name: 'Username', set: true }] }] });
  const renamed = externalForm(accented);
  assert.deepEqual(droppedWithSecrets(accented, { ...renamed, principals: renamed.principals.map(p => ({ ...p, name: 'äpfel' })) }), ['Äpfel'],
    'the server folds A-Z only, so another case of Ä is another principal');
});

test('each protocol has its secret names; Custom names are free; states never carry a value', () => {
  assert.deepEqual(fixedSecretNames('Basic'), ['Username', 'Password']);
  assert.deepEqual(fixedSecretNames('Oauth'), ['ClientId', 'ClientSecret']);
  assert.deepEqual(fixedSecretNames('Password'), ['Password']);
  assert.deepEqual(fixedSecretNames('NoAuthentication'), []);
  assert.equal(fixedSecretNames('Custom'), null);
  assert.deepEqual(secretRows(['Username', 'Password'], [{ name: 'username', set: true }]), [{ name: 'Username', set: true }, { name: 'Password', set: false }]);
  assert.deepEqual(secretRows(null, [{ name: 'ApiKey', set: true }]), [{ name: 'ApiKey', set: true }]);
});

test('the lists load in the server order; a 403 names the permission and removes the rows', async () => {
  let fail = false;
  const order = [named({ name: 'Zeta' }), named({ name: 'Alpha' })];
  const state = new CredentialListState({
    ...credentialsApi(async () => []),
    listNamed: async () => { if (fail) throw new ApiError(403, 'INSUFFICIENT_ACCESS'); return order; },
    listExternal: async () => [external()],
  }, t);
  await state.load();
  assert.deepEqual(state.named.map(n => n.name), ['Zeta', 'Alpha']);
  assert.equal(state.external.length, 1);
  fail = true;
  await state.load(true);
  assert.deepEqual([state.named, state.external, state.error, state.loading], [[], [], 'setup.credentials.noAccess', false]);
  const refused = Object.assign(new ApiError(400, 'FIELD_INTEGRITY_EXCEPTION'), { message: 'Changing the protocol clears secrets.' });
  assert.equal(credentialFailure(refused, t), 'Changing the protocol clears secrets.', 'the server’s own words');
});

test('picklist values are put in words, and unknown ones show as they are', () => {
  assert.equal(valueLabel(t, 'kind', 'Legacy'), 'setup.credentials.kind.Legacy');
  assert.equal(valueLabel(t, 'protocol', 'Oauth'), 'setup.credentials.protocol.Oauth');
  assert.equal(valueLabel(t, 'protocol', 'Jwt'), 'Jwt');
});

test('every setup.credentials key the page uses is in all five catalogs, and Hebrew has its own words', async () => {
  const read = async (path: string) => readFile(new URL(path, import.meta.url), 'utf8');
  const sources = await Promise.all(['NamedCredentials.vue', 'NamedCredentialEditor.vue', 'ExternalCredentialEditor.vue', 'CredentialSecretsModal.vue',
    'credentials-api.ts', 'SetupHome.vue'].map(file => read(`../src/setup/${file}`)));
  const used = new Set(sources.flatMap(source => [...source.matchAll(/'(setup\.credentials\.[A-Za-z]+(?:\.[A-Za-z]+)?)'/g)].map(m => m[1]!)));
  const dynamic = [
    ...['SecuredEndpoint', 'Legacy'].map(v => `kind.${v}`), ...['Enabled', 'Disabled'].map(v => `status.${v}`),
    ...['NoAuthentication', 'Basic', 'Custom', 'Oauth', 'Password'].map(v => `protocol.${v}`), ...['Anonymous', 'NamedUser'].map(v => `principalType.${v}`),
    'generateAuthorizationHeader', 'allowMergeFieldsInHeader', 'allowMergeFieldsInBody',
  ].map(k => `setup.credentials.${k}`);
  for (const key of dynamic) used.add(key);
  assert.ok(used.size > 60, `found ${used.size} keys`);
  const catalog = async (code: string): Promise<Record<string, string>> => JSON.parse(await read(`../../locales/messages/${code}.json`));
  const english = await catalog('en_US'), hebrew = await catalog('iw');
  const keys = new Set([...used, ...Object.keys(english).filter(k => k.startsWith('setup.credentials.'))]);
  for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
    const messages = await catalog(code);
    for (const key of keys) assert.ok(typeof messages[key] === 'string' && messages[key]!.trim() !== '', `${code}: ${key}`);
  }
  for (const key of keys) assert.notEqual(hebrew[key], english[key], `iw: ${key}`);
});
