import test from 'node:test';
import assert from 'node:assert/strict';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import { isPersonType } from '../src/records/record-type.ts';
import { accountSections } from '../src/records/person-account.ts';
import { cell, listRows } from '../src/records/list-state.ts';
import { contactRecipients, emailDefaults } from '../src/records/email-state.ts';

test('Contacts list marks a person Contact and links to its Account, Recently Viewed excludes it', () => {
  const person = { Id: '003', Name: 'Ada', AccountId: '001', IsPersonAccount: true };
  const rows = [person, { Id: '002' }];
  assert.deepEqual(listRows('Contact', rows, false), rows);
  assert.deepEqual(cell('Contact', person, { name: 'Name', nameField: true }), {
    text: 'Ada', to: '/r/Account/001', person: true,
  });
  assert.deepEqual(listRows('Contact', rows, true), [rows[1]]);
  assert.deepEqual(listRows('Account', rows, true), rows);
});

test('PersonAccount form replaces Name with described person fields', () => {
  assert.ok(isPersonType({ developerName: 'PersonAccount' }));
  assert.ok(!isPersonType({ developerName: 'Business_Account' }));
  const names = ['FirstName', 'LastName', 'PersonEmail', 'PersonMobilePhone', 'PersonBirthdate', 'PersonMailingAddress', 'X__pc', 'Phone', 'Y__c'];
  const fields = ['Name', 'Industry', ...names].map(name => ({ name }));
  const sections = accountSections([], fields, true);
  assert.deepEqual(sections.flatMap(s => s.rows.flat(1).flatMap(i => i.fields)), names);
  assert.deepEqual(emailDefaults('Account', { Id: '001', PersonContactId: '003', Email: 'a@example.org' }),
    { relatedRecordId: '001', recipientId: '003', to: 'a@example.org' });
});


test('Business save keeps PersonaScore and the Account picker isolates person and business writes and expands mailing address parts', async t => {
  const writes: unknown[] = [];
  const fields = ['Name', 'LastName', 'PersonMailingAddress', 'PersonMailingCity', 'Industry', 'PersonaScore'].map(name => ({
    name, type: 'string', createable: true, compoundFieldName: name === 'PersonMailingCity' ? 'PersonMailingAddress' : null,
  }));
  const recordTypeInfos = ['Business_Account', 'PersonAccount'].map(developerName =>
    ({ developerName, recordTypeId: developerName, available: true }));
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/describe')) return Response.json({ fields, recordTypeInfos });
    if (url.endsWith('/layouts')) {
      const layoutComponents = fields.map(f => ({ type: 'Field', value: f.name }));
      return Response.json({ layouts: [{ editLayoutSections: [{ layoutRows: [{ layoutItems: [{ layoutComponents }] }] }] }] });
    }
    if (init.method === 'POST' && url.endsWith('/Account')) {
      writes.push(JSON.parse(String(init.body)));
      return Response.json({ id: 'new' });
    }
    return Response.json({ records: [] });
  });
  await bootstrap();
  t.after(signOut);
  for (const type of recordTypeInfos) {
    const state = new FormState();
    await state.open('Account', '', '', { Name: 'Business', LastName: 'Person', PersonMailingCity: 'Paris', Industry: 'Tech', PersonaScore: '42' });
    assert.ok(state.needsRecordType);
    state.recordTypeId = type.recordTypeId;
    assert.equal(await state.save(), 'new');
  }
  assert.deepEqual(writes, [
    { RecordTypeId: 'Business_Account', Name: 'Business', Industry: 'Tech', PersonaScore: '42' },
    { RecordTypeId: 'PersonAccount', LastName: 'Person', PersonMailingCity: 'Paris' },
  ]);
});

test('email picker reads the person indicator and retains the Contact id', async t => {
  const contact = { Id: '003', Name: 'Ada', Email: 'ada@example.org', IsPersonAccount: true };
  t.mock.method(globalThis, 'fetch', async (url: string) => {
    if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/describe')) return Response.json({ fields: Object.keys(contact).map(name => ({ name })) });
    if (url.includes('query?q=')) {
      assert.match(decodeURIComponent(url), /SELECT Id,Name,Email,IsPersonAccount FROM Contact/);
      return Response.json({ records: [contact] });
    }
    return Response.json({});
  });
  await bootstrap();
  t.after(signOut);
  assert.deepEqual(await contactRecipients(), [contact]);
});

test('only a person Account offers the email contact picker', async () => {
  const { showContactPicker } = await import('../src/records/email-state.ts');
  assert.ok(showContactPicker('Account', '003'));
  for (const object of ['Account', 'Contact', 'Lead', 'Opportunity'])
    assert.equal(showContactPicker(object, undefined), false);
  assert.equal(showContactPicker('Opportunity', '003'), false);
});

test('Contact list adds missing outer fields without changing a nested SELECT', async () => {
  const { contactQuery } = await import('../src/records/list-state.ts');
  const nested = "(SELECT AccountId, IsPersonAccount FROM Children WHERE Name = 'x) FROM y')";
  const fields = ['IsPersonAccount', 'AccountId'].map(name => ({ name }));
  const query = 'SELECT Name, ' + nested + ', AccountId FROM Contact';
  const expected = query.replace('AccountId FROM Contact', 'AccountId,IsPersonAccount FROM Contact');
  assert.equal(contactQuery(query, fields), expected);
  assert.equal(contactQuery(expected, fields), expected);
  assert.equal(contactQuery(query, []), query);
});

test('person indicators use localized text alone inside native options', async () => {
  const { readFileSync } = await import('node:fs');
  const source = (name: string) => readFileSync(new URL('../src/records/' + name + '.vue', import.meta.url), 'utf8');
  for (const name of ['FieldInput', 'PolyLookupInput', 'EmailDialog']) {
    assert.match(source(name), /<option\b[^>]*>[^<]*<PersonIndicator\b[^>]*text-only/);
    assert.doesNotMatch(source(name), /👤/);
  }
  assert.match(source('ObjectListView'), /<PersonIndicator\b/);
  assert.match(source('PersonIndicator'), /v-if="textOnly".*t\('record.personAccount'\)/);
  assert.match(source('PersonIndicator'), /role="img".*:aria-label="t\('record.personAccount'\)"/);
});
