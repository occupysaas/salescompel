import test from 'node:test';
import assert from 'node:assert/strict';
import { navigation, liveNavigation, type NavItem } from '../src/app/navigation.ts';
const object = (name: string, queryable = true) => ({ name, label: name, labelPlural: name, queryable, createable: true });
const flatten = (items: NavItem[]): NavItem[] => items.flatMap(i => [i, ...flatten(i.children ?? [])]);
test('live destinations follow the queryable catalog without changing the inventory', () => {
  const items = flatten(liveNavigation(navigation, [object('Account'), object('Contact')]));
  for (const key of ['accounts', 'contacts']) assert.equal(items.find(i => i.key === key)?.state, 'live');
  assert.equal(items.find(i => i.key === 'leads')?.state, 'planned');
  assert.equal(items.find(i => i.key === 'home')?.state, 'planned');
  assert.equal(flatten(liveNavigation(navigation, [object('Lead')])).find(i => i.key === 'leads')?.path, '/o/Lead');
  assert.equal(items.find(i => i.key === 'recentlyViewed')?.path, undefined);
  assert.equal(flatten(navigation).find(i => i.key === 'accounts')?.state, 'planned');
});
test('custom objects are sorted by plural label and nonqueryable objects stay unavailable', () => {
  const items = liveNavigation(navigation, [object('Zebra__c'), object('Alpha__c'), object('Hidden__c', false), object('Account', false)]);
  assert.deepEqual(items.find(i => i.key === 'objects')?.children?.map(i => i.object), ['Alpha__c', 'Zebra__c']);
  assert.equal(flatten(items).find(i => i.key === 'accounts')?.state, 'planned');
  assert.equal(flatten(items).some(i => i.object === 'Hidden__c'), false);
});
