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
  assert.equal(flatten(navigation).find(i => i.key === 'accounts')?.state, 'planned');
});
// Its list page offers an object's views (All, Recently Viewed, My …).
test('objects are links without entries for their list views', () => {
  const items = flatten(liveNavigation(navigation, [object('Account'), object('Contact')]));
  for (const key of ['accounts', 'contacts']) {
    const found = items.filter(i => i.key === key);
    assert.ok(found.length > 1);
    assert.ok(found.every(i => !i.children), key);
  }
});
test('custom objects are sorted by plural label and nonqueryable objects stay unavailable', () => {
  const items = liveNavigation(navigation, [object('Zebra__c'), object('Alpha__c'), object('Hidden__c', false), object('Account', false)]);
  assert.deepEqual(items.find(i => i.key === 'objects')?.children?.map(i => i.object), ['Alpha__c', 'Zebra__c']);
  assert.equal(flatten(items).find(i => i.key === 'accounts')?.state, 'planned');
  assert.equal(flatten(items).some(i => i.object === 'Hidden__c'), false);
});

test('only the first live entry for an object can be current across groups', () => {
  const items = flatten(liveNavigation(navigation, [object('Account'), object('Contact')]));
  for (const name of ['Account', 'Contact']) {
    const duplicates = items.filter(i => i.object === name && i.state === 'live');
    assert.ok(duplicates.length > 1);
    assert.equal(duplicates[0]?.currentEligible, true);
    assert.ok(duplicates.slice(1).every(i => i.currentEligible === false));
  }
});

test('Products and Price Books open their live lists', () => {
  const items = flatten(liveNavigation(navigation, [object('Product2'), object('Pricebook2')]));
  for (const [key, path] of [['products', '/o/Product2'], ['priceBooks', '/o/Pricebook2']]) {
    const found = items.filter(i => i.key === key);
    assert.ok(found.length); assert.ok(found.every(i => i.state === 'live' && i.path === path), key);
  }
});

test('all three Analytics destinations are live without an object catalog', () => {
  for (const inventory of [navigation, liveNavigation(navigation, [])]) {
    const analytics = flatten(inventory).filter(i => i.key === 'analytics');
    assert.equal(analytics.length, 3);
    assert.ok(analytics.every(i => i.state === 'live' && i.path === '/analytics'));
  }
});

test('analytics routes resolve lists and saved report runs under one tab shell', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const shell = {}, reports = {}, dashboards = {}, report = {};
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ analytics: shell, reports, dashboards, report }) });
  await router.push('/analytics');
  assert.equal(router.currentRoute.value.path, '/analytics/reports');
  for (const [path, component] of [['/analytics/reports', reports], ['/analytics/dashboards', dashboards], ['/analytics/reports/00O1', report]] as const) {
    const matched = router.resolve(path).matched;
    assert.equal(matched.at(-2)?.components?.default, shell);
    assert.equal(matched.at(-1)?.components?.default, component);
  }
});

test('one Analytics item is eligible and marks nested Analytics pages current', async () => {
  const analytics = flatten(liveNavigation(navigation, [])).filter(i => i.key === 'analytics');
  assert.equal(analytics.filter(i => i.currentEligible).length, 1);
  const { isCurrentNavigation } = await import('../src/app/navigation.ts');
  for (const path of ['/analytics', '/analytics/reports/new', '/analytics/reports/r/edit', '/analytics/dashboards']) assert.equal(isCurrentNavigation(analytics[0]!, path), true);
  assert.equal(isCurrentNavigation(analytics[1]!, '/analytics/reports'), false);
  assert.equal(isCurrentNavigation(analytics[0]!, '/analytics-other'), false);
});

test('report creation and editing resolve to the builder', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const builder = {};
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ reportBuilder: builder }) });
  for (const path of ['/analytics/reports/new', '/analytics/reports/r/edit']) assert.equal(router.resolve(path).matched.at(-1)?.components?.default, builder);
});

test('Sales and Marketing both open the campaign list', () => {
  const items = liveNavigation(navigation, [object('Campaign')]);
  for (const group of ['sales', 'marketing']) {
    const tab = items.find(i => i.key === group)?.children?.find(i => i.key === 'campaigns');
    assert.equal(tab?.state, 'live');
    assert.equal(tab?.path, '/o/Campaign');
  }
});
