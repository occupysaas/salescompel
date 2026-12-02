import test from 'node:test';
import assert from 'node:assert/strict';
import { sections, relatedQuery } from '../src/records/layout.ts';
const detail = [{ heading: 'First', useHeading: true, columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }, { layoutComponents: [{ type: 'Field', value: 'Phone' }] }] }] }, { heading: 'Second', columns: 1, layoutRows: [] }];
test('sections preserve headings, order, rows and columns; empty edit falls back to detail', () => {
  const layout = { layouts: [{ detailLayoutSections: detail, editLayoutSections: [] }] };
  assert.deepEqual(sections(layout, 'detail').map(s => [s.heading, s.columns, s.rows.map(r => r.map(i => i.fields))]), [['First', 2, [[['Name'], ['Phone']]]], ['Second', 1, []]]);
  assert.deepEqual(sections(layout, 'edit'), sections(layout, 'detail'));
  layout.layouts[0]!.editLayoutSections = [detail[1]!] as never;
  assert.equal(sections(layout, 'edit')[0]?.heading, 'Second');
});
export const related = { name: 'Contacts', label: 'Contacts', sobject: 'Contact', field: 'AccountId', columns: ['Name', 'Title', 'Email', 'Phone'].map(name => ({ name, label: name })), limitRows: 5, sort: [{ column: 'Name', ascending: true }] };
test('related query uses layout columns, validated parent ID, stable sort and limit', () => {
  assert.equal(relatedQuery(related, '001000000000001AAA', 5), "SELECT Id,Name,Title,Email,Phone FROM Contact WHERE AccountId = '001000000000001AAA' ORDER BY Name NULLS LAST, Id LIMIT 5");
  assert.match(relatedQuery({ ...related, sort: [{ column: 'Title', ascending: false }] }, '001000000000001', 50), /ORDER BY Title DESC NULLS LAST, Id LIMIT 50$/);
  for (const id of ['', '001', "001000000000001' OR Name != '", 'a'.repeat(19)]) assert.throws(() => relatedQuery(related, id, 5));
  assert.throws(() => relatedQuery({ ...related, field: 'Bad field' }, 'a'.repeat(15), 5));
  assert.throws(() => relatedQuery(related, 'a'.repeat(15), -1));
});

test('opportunity history honours describe descending direction before limiting to five rows', () => {
  const history = { name: 'OpportunityHistories', label: 'Opportunity Histories', sobject: 'OpportunityHistory', field: 'OpportunityId', columns: [{ name: 'StageName', label: 'Stage' }, { name: 'CreatedDate', label: 'Created Date' }], sort: [{ column: 'CreatedDate', ascending: false }] };
  assert.equal(relatedQuery(history, '006000000000001AAA', 5), "SELECT Id,StageName,CreatedDate FROM OpportunityHistory WHERE OpportunityId = '006000000000001AAA' ORDER BY CreatedDate DESC NULLS LAST, Id LIMIT 5");
});
