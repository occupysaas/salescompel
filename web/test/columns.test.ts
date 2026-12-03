import test from 'node:test';
import assert from 'node:assert/strict';
import { listColumns, listQuery } from '../src/records/columns.ts';
import type { Description, Field } from '../src/api.ts';
const field = (name: string, type = 'string', extra = {}) => ({ name, type, ...extra }) as Field;
const fields = [field('Id', 'id'), field('Name', 'string', { nameField: true }), field('Hidden'), field('Description', 'textarea'), field('BillingAddress', 'address'), field('BillingCity', 'string', { compoundFieldName: 'BillingAddress' }), field('OwnerId', 'reference', { relationshipName: 'Owner' }), field('Phone'), field('Website'), field('Type'), field('Industry')];
const d: Description = { name: 'Account', fields: fields.filter(f => f.name !== 'Hidden') };
const section = (names: string[]) => ({ layoutRows: names.map(value => ({ layoutItems: [{ layoutComponents: [{ type: 'Field', value }] }] })) });
const layout = { layouts: [{ detailLayoutSections: [section(['Name', 'Hidden', 'Description', 'BillingAddress', 'BillingCity', 'OwnerId', 'Phone', 'Website', 'Type', 'Industry']), section(['Industry'])] }] };
test('name then four readable non-textarea non-compound fields from first detail section', () => {
  assert.deepEqual(listColumns(d, layout).map(f => f.name), ['Name', 'OwnerId', 'Phone', 'Website', 'Type']);
  assert.equal(listQuery('Account', listColumns(d, layout), 'Name', 'DESC'), 'SELECT Id,Name,Owner.Name,Phone,Website,Type FROM Account ORDER BY Name DESC NULLS LAST, Id');
});
test('only first section, no duplicates, no reference without relationshipName', () => {
  assert.deepEqual(listColumns(d, { layouts: [{ detailLayoutSections: [section(['Name', 'Name', 'Phone', 'Phone']), section(['Website'])] }] }).map(f => f.name), ['Name', 'Phone']);
  assert.deepEqual(listColumns(d, { layouts: [] }).map(f => f.name), ['Name']);
  assert.equal(listQuery('Account', listColumns(d, layout), 'OwnerId', 'ASC'), 'SELECT Id,Name,Owner.Name,Phone,Website,Type FROM Account ORDER BY Owner.Name ASC NULLS LAST, Id');
  assert.throws(() => listQuery('Account WHERE Name != null', fields, 'Name', 'ASC'));
});
test('a filter stands between the object and the sort order', () => {
  assert.equal(listQuery('Account', listColumns(d, layout), 'Name', 'DESC', 'IsConverted = false'), 'SELECT Id,Name,Owner.Name,Phone,Website,Type FROM Account WHERE IsConverted = false ORDER BY Name DESC NULLS LAST, Id');
});
