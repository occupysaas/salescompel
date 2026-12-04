import test from 'node:test';
import assert from 'node:assert/strict';
import { isSearchResponse, isViewedRecordResponse } from './helpers/search-responses.ts';
const response = (path: string, q: string, method = 'GET') => ({ url: () => `https://example.invalid/services/data/v65.0/${path}?${new URLSearchParams({ q })}`, request: () => ({ method: () => method }) });
test('search journey barriers match the intended debounce and FOR VIEW responses only', () => {
  assert.equal(isSearchResponse(response('parameterizedSearch', 'unique'), 'unique'), true);
  assert.equal(isSearchResponse(response('parameterizedSearch', 'older'), 'unique'), false);
  const view = "SELECT Id FROM Account WHERE Id = '001record' FOR VIEW";
  assert.equal(isViewedRecordResponse(response('query', view), ['001record']), true);
  assert.equal(isViewedRecordResponse(response('query', view.replace(' FOR VIEW', '')), ['001record']), false);
  assert.equal(isViewedRecordResponse(response('query', view), ['001other']), false);
  assert.equal(isViewedRecordResponse(response('query', view, 'POST'), ['001record']), false);
  assert.equal(isViewedRecordResponse(response('query', view.replace('Account', 'Contact')), ['001record']), false);
});
