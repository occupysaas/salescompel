import test from 'node:test';
import assert from 'node:assert/strict';
import { duplicateWarning } from '../src/api.ts';

test('duplicateWarning lists each existing record once, with its name', () => {
  const warning = duplicateWarning({
    allowSave: true, duplicateRule: 'Standard_Contact_Duplicate_Rule', errorMessage: 'Use one of these records?',
    matchResults: [
      { entityType: 'Contact', matchRecords: [
        { record: { attributes: { type: 'Contact' }, Id: '003A', Name: 'Ada Lovelace' } },
        { record: { attributes: { type: 'Contact' }, Id: '003B' } },
      ] },
      { entityType: 'Lead', matchRecords: [{ record: { Id: '00QA', Name: 'Ada L.' } }, { record: { attributes: { type: 'Contact' }, Id: '003A', Name: 'Ada Lovelace' } }, { record: {} }] },
    ],
  });
  assert.deepEqual(warning, { message: 'Use one of these records?', allowSave: true, records: [
    { id: '003A', object: 'Contact', name: 'Ada Lovelace' }, { id: '003B', object: 'Contact', name: '003B' }, { id: '00QA', object: 'Lead', name: 'Ada L.' },
  ] });
});

test('duplicateWarning treats anything but allowSave true as blocked', () => {
  assert.deepEqual(duplicateWarning({ allowSave: 'true', matchResults: 'x' }), { message: '', allowSave: false, records: [] });
  assert.equal(duplicateWarning(undefined), undefined);
  assert.equal(duplicateWarning('text'), undefined);
});
