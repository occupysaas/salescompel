import test from 'node:test';
import assert from 'node:assert/strict';
import { readCollapsed, readCollapsedGroups, containsCurrent, groupOpen, SIDEBAR_KEY, GROUPS_KEY } from '../src/app/sidebar.ts';
import type { NavItem } from '../src/app/navigation.ts';

const store = (value: string | null) => ({ getItem: () => value });
const throwing = { getItem: () => { throw new Error('denied'); } };

test('readCollapsed is true only for "collapsed"', () => {
  assert.equal(SIDEBAR_KEY, 'salescompel.sidebar');
  assert.equal(readCollapsed(store('collapsed')), true);
  assert.equal(readCollapsed(store('x')), false);
  assert.equal(readCollapsed(store(null)), false);
  assert.equal(readCollapsed(undefined), false);
  assert.equal(readCollapsed(throwing), false);
});

test('readCollapsedGroups keeps only strings from valid JSON arrays', () => {
  assert.equal(GROUPS_KEY, 'salescompel.navGroups');
  assert.deepEqual(readCollapsedGroups(store('["sales"]')), ['sales']);
  assert.deepEqual(readCollapsedGroups(store('{')), []);
  assert.deepEqual(readCollapsedGroups(store('{"a":1}')), []);
  assert.deepEqual(readCollapsedGroups(store('[1,"x"]')), ['x']);
  assert.deepEqual(readCollapsedGroups(store(null)), []);
  assert.deepEqual(readCollapsedGroups(throwing), []);
});

test('groupOpen forces the group holding the current page open', () => {
  assert.equal(groupOpen('sales', ['sales'], true), true);
  assert.equal(groupOpen('sales', ['sales'], false), false);
  assert.equal(groupOpen('sales', [], false), true);
});

test('containsCurrent finds a live descendant', () => {
  const sales: NavItem = { key: 'sales', label: 'Sales', state: 'planned', children: [
    { key: 'leads', label: 'Leads', state: 'live', object: 'Lead', path: '/o/Lead', currentEligible: true },
  ] };
  assert.equal(containsCurrent(sales, '/o/Lead'), true);
  assert.equal(containsCurrent(sales, '/o/Account'), false);
});
