import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { homeQueries, marketingQueries, salesQueries, serviceQueries, todayIn, type HomeContext, type Queries } from '../src/home/home-queries.ts';

const userId = '005000000000001AAA';
const context = (scope: 'mine' | 'all', id = userId): HomeContext => ({ userId: id, scope, today: '2026-12-24' });
const pages = { home: homeQueries, sales: salesQueries, marketing: marketingQueries, service: serviceQueries };
const owned = (queries: Queries) => Object.entries(queries).filter(([, q]) => q.soql.includes(`wnerId = '${userId}'`)).map(([key]) => key);

test('Mine limits deals and leads to the person, All does not', () => {
  for (const build of [homeQueries, salesQueries]) {
    const mine = build(context('mine')), all = build(context('all'));
    for (const [key, q] of Object.entries(mine)) {
      if (/FROM (Opportunity|Lead) /.test(q.soql)) assert.ok(owned(mine).includes(key), key);
    }
    assert.deepEqual(owned(all).filter(key => /FROM (Opportunity|Lead) /.test(all[key]!.soql)), []);
    assert.ok(owned(all).includes('tasks'));
  }
  assert.ok(owned(salesQueries(context('all'))).includes('forecast'));
  assert.ok(owned(salesQueries(context('all'))).includes('quota'));
});
test('Marketing and Service do not change with the scope', () => {
  for (const build of [marketingQueries, serviceQueries]) assert.deepEqual(build(context('mine')), build(context('all')));
});
test('a user ID cannot add to a query', () => {
  const soql = salesQueries(context('mine', "005' OR Name != 'x")).pipeline!.soql;
  assert.match(soql, /OwnerId = '005ORNamex'/);
});
test('every page fits one batch', () => {
  for (const [name, build] of Object.entries(pages)) assert.ok(Object.keys(build(context('mine'))).length <= 25, name);
});
test("today is the person's day, not the browser's", () => {
  assert.equal(todayIn('Pacific/Kiritimati', new Date('2026-12-31T11:00:00Z')), '2027-01-01');
  assert.equal(todayIn('America/Los_Angeles', new Date('2026-12-01T03:00:00Z')), '2026-11-30');
  assert.match(todayIn('Not/AZone', new Date('2026-12-15T12:00:00Z')), /^2026-12-1[456]$/);
});
// internal/platform/home_queries_test.go runs this file against the server as a Standard User.
test('the queries are the ones the server test runs', async () => {
  const file = new URL('../../internal/platform/testdata/home/queries.json', import.meta.url);
  const built = Object.fromEntries(Object.entries(pages).flatMap(([name, build]) =>
    (['mine', 'all'] as const).map(scope => [`${name}/${scope}`, Object.fromEntries(Object.entries(build(context(scope))).map(([k, q]) => [k, q.soql]))])));
  assert.deepEqual(JSON.parse(await readFile(file, 'utf8')), built, 'write the new queries to internal/platform/testdata/home/queries.json');
});
