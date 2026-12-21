import type { Field, RecordData } from '../api.ts';
import type { ViewSection } from './layout.ts';

const preferred = ['Salutation', 'FirstName', 'LastName', 'PersonEmail', 'PersonMobilePhone',
  'PersonBirthdate', 'PersonTitle', 'PersonDepartment', 'PersonMailingAddress'];
const shared = ['OwnerId', 'Phone', 'Description'];
const mailingParts = ['PersonMailingStreet', 'PersonMailingCity', 'PersonMailingState',
  'PersonMailingPostalCode', 'PersonMailingCountry'];
const standard = new Set([...preferred, ...mailingParts, 'PersonHomePhone', 'PersonOtherPhone',
  'PersonLeadSource', 'PersonHasOptedOutOfEmail', 'PersonDoNotCall']);

export function personField(name: string) {
  return standard.has(name) || name.endsWith('__pc');
}

export function accountSections(base: ViewSection[], fields: Field[], person: boolean, edit = false): ViewSection[] {
  if (!fields.some(f => f.name === 'IsPersonAccount' || personField(f.name))) return base;
  if (!person) return base.map(s => ({ ...s, rows: s.rows.map(row => row.map(item => ({
    ...item, fields: item.fields.filter(n => !personField(n) && !['IsPersonAccount', 'PersonContactId'].includes(n)),
  })).filter(i => i.fields.length)).filter(row => row.length) })).filter(s => s.rows.length);

  const names = fields.map(f => f.name);
  const parts = names.filter(n => mailingParts.includes(n));
  const personal = [...new Set([...preferred, ...names.filter(personField)])].filter(n =>
    names.includes(n) && !(parts.includes(n) && names.includes('PersonMailingAddress')) &&
    !['IsPersonAccount', 'PersonContactId'].includes(n));
  const common = names.filter(n => shared.includes(n) || n.endsWith('__c'));
  return [personal, common].filter(group => group.length).map(group => ({
    heading: '', useHeading: false, columns: 1,
    rows: group.map(n => [{ fields: edit && n === 'PersonMailingAddress' && parts.length ? parts : [n] }]),
  }));
}

export function personAccountPath(object: string, record: RecordData) {
  if (object === 'Contact' && record.IsPersonAccount && record.AccountId)
    return '/r/Account/' + encodeURIComponent(String(record.AccountId));
}
