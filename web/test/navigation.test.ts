import test from 'node:test';
import assert from 'node:assert/strict';
import { navigation, liveNavigation, isCurrentNavigation, setupNavigation, type NavItem } from '../src/app/navigation.ts';
const object = (name: string, queryable = true) => ({ name, label: name, labelPlural: name, queryable, createable: true });
const flatten = (items: NavItem[]): NavItem[] => items.flatMap(i => [i, ...flatten(i.children ?? [])]);
const all = ['Lead', 'Contact', 'Account', 'Opportunity', 'Quote', 'Campaign', 'Product2', 'Pricebook2'].map(name => object(name));
const shape = (items: NavItem[]): unknown[] => items.map(i => i.children ? { [i.key]: shape(i.children) } : `${i.key} ${i.path}`);
test('every sidebar entry opens a page', () => {
  assert.deepEqual(shape(liveNavigation(navigation, all, true)), [
    'home /',
    { sales: ['leads /o/Lead', 'contacts /o/Contact', 'accounts /o/Account', 'opportunities /o/Opportunity', 'quotes /o/Quote', 'campaigns /o/Campaign', 'products /o/Product2', 'priceBooks /o/Pricebook2', 'analytics /analytics'] },
    { marketing: ['campaigns /o/Campaign', 'contacts /o/Contact', 'leads /o/Lead', 'listEmails /list-emails', 'analytics /analytics'] },
    'products /o/Product2',
    { automation: ['flows /setup/flows', 'workflowRules /setup/workflow-rules', 'assignmentRules /setup/assignment-rules'] },
  ]);
});
test('Automation needs access to Setup', () => {
  assert.equal(liveNavigation(navigation, all, false).some(i => i.key === 'automation'), false);
});
test('objects the user cannot query are left out', () => {
  const items = flatten(liveNavigation(navigation, [object('Account'), object('Lead', false)], false));
  assert.deepEqual(items.filter(i => i.object).map(i => i.object), ['Account']);
});
test('custom objects follow Sales, sorted by plural label', () => {
  const items = liveNavigation(navigation, [object('Zebra__c'), object('Alpha__c'), object('Hidden__c', false)], false);
  assert.equal(items.findIndex(i => i.key === 'objects'), items.findIndex(i => i.key === 'sales') + 1);
  assert.deepEqual(items.find(i => i.key === 'objects')?.children?.map(i => i.object), ['Alpha__c', 'Zebra__c']);
});

test('only the first entry for a page can be current across groups', () => {
  const items = flatten(liveNavigation(navigation, all, true));
  for (const path of ['/o/Contact', '/o/Lead', '/o/Campaign', '/o/Product2', '/analytics']) {
    const same = items.filter(i => i.path === path);
    assert.ok(same.length > 1, path);
    assert.deepEqual(same.map(i => i.currentEligible), same.map((_, index) => index === 0), path);
  }
});

test('one entry is current on Home, list email and Setup pages', () => {
  const items = [...flatten(liveNavigation(navigation, all, true)), setupNavigation(true)!];
  for (const [path, key] of [['/', 'home'], ['/list-emails', 'listEmails'], ['/list-emails/1', 'listEmails'], ['/setup', 'setup'], ['/setup/territories', 'setup'],
    ['/setup/flows', 'flows'], ['/setup/flows/Mine', 'flows'], ['/setup/flow-failures', 'setup'], ['/setup/workflow-rules', 'workflowRules'], ['/setup/assignment-rules/1', 'assignmentRules']] as const) {
    assert.deepEqual(items.filter(i => isCurrentNavigation(i, path)).map(i => i.key), [key], path);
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
  const analytics = flatten(liveNavigation(navigation, [], false)).filter(i => i.key === 'analytics');
  assert.equal(analytics.filter(i => i.currentEligible).length, 1);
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
