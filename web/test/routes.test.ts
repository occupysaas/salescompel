import test from 'node:test';
import assert from 'node:assert/strict';
import { canonicalObject, sessionLanguage, signedOutRedirect } from '../src/app/routing.ts';
import { createRouter, createMemoryHistory } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
test('app routes resolve all page shapes and preserve new-record query', () => {
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  for (const path of ['/', '/signed-out', '/o/Thing__c', '/o/Thing__c/new?parent=Parent__c:001', '/r/Thing__c/001', '/r/Thing__c/001/edit', '/r/Thing__c/001/related/Children']) {
    assert.ok(router.resolve(path).matched.length, path);
    assert.notEqual(router.resolve(path).name, 'not-found');
  }
  assert.equal(router.resolve('/o/Thing__c/new?parent=Parent__c:001').query.parent, 'Parent__c:001');
  assert.equal(router.resolve('/unknown').name, 'not-found');
});
test('object matching is case insensitive and excludes unavailable objects', () => {
  const objects = [{ name: 'Thing__c', queryable: true }, { name: 'Hidden__c', queryable: false }];
  assert.equal(canonicalObject('thing__C', objects), 'Thing__c');
  assert.equal(canonicalObject('Hidden__c', objects), null);
  assert.equal(canonicalObject('Unknown', objects), null);
});
test('signed-out redirects preserve the full hash return route', () => {
  assert.deepEqual(signedOutRedirect('/r/Thing__c/001?x=1'), { path: '/signed-out', query: { return: '#/r/Thing__c/001?x=1' } });
});
test('session language maps Salesforce keys with browser preference and English fallback', () => {
  for (const [key, code] of Object.entries({ en_US: 'en_US', fr: 'fr', de: 'de', pt_BR: 'pt_BR', iw: 'iw', he: 'iw' })) assert.equal(sessionLanguage(key, ''), code);
  assert.equal(sessionLanguage('unknown', 'iw'), 'iw');
  assert.equal(sessionLanguage('unknown', 'unknown'), 'en_US');
});
test('live list and form routes use their supplied components', () => {
  const list = { render: () => null }; const form = { render: () => null };
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ objectList: list, recordForm: form }) });
  assert.equal(router.resolve('/o/Thing__c').matched.at(-1)?.components?.default, list);
  assert.equal(router.resolve('/o/Thing__c/new').matched.at(-1)?.components?.default, form);
});

test('an explicit browser language survives a new session bootstrap', () => {
  assert.equal(sessionLanguage('en_US', 'iw'), 'iw');
  assert.equal(sessionLanguage('fr', ''), 'fr');
});

test('regional language tags resolve to registered catalogs with stored preference first', () => {
  assert.equal(sessionLanguage('fr_CA', ''), 'fr');
  assert.equal(sessionLanguage('de-AT', 'HE-il'), 'iw');
  assert.equal(sessionLanguage('pt-BR', 'unsupported'), 'pt_BR');
  assert.equal(sessionLanguage('fr', 'en-US'), 'en_US');
  assert.equal(sessionLanguage('de', 'constructor'), 'de');
});

test('a registration named new keeps its detail page beside the create form', () => {
  const editor = { render: () => null }; const detail = { render: () => null };
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ externalServiceEditor: editor, externalServiceDetail: detail }) });
  for (const name of ['new', 'New', 'NEW', 'Shop']) assert.equal(router.resolve(`/setup/external-services/${name}`).matched.at(-1)?.components?.default, detail, name);
  assert.equal(router.resolve('/setup/external-services/new-service').matched.at(-1)?.components?.default, editor);
  assert.equal(router.resolve('/setup/external-services/new/edit').matched.at(-1)?.components?.default, editor);
});
