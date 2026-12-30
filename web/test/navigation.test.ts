import test from 'node:test';
import assert from 'node:assert/strict';
import { navigation, liveNavigation, isCurrentNavigation, areaFor, type NavItem } from '../src/app/navigation.ts';
const object = (name: string, queryable = true) => ({ name, label: name, labelPlural: name, queryable, createable: true });
const flatten = (items: NavItem[]): NavItem[] => items.flatMap(i => [i, ...flatten(i.children ?? [])]);
const all = ['Lead', 'Contact', 'Account', 'Opportunity', 'Quote', 'Campaign', 'Product2', 'Pricebook2', 'ForecastingItem'].map(name => object(name));
const shape = (items: NavItem[]): unknown[] => items.map(i => i.children ? { [i.key]: shape(i.children) } : `${i.key} ${i.path}`);
const area = (areas: NavItem[], key: string) => areas.find(i => i.key === key)!;
const commerce = { commerce: ['products /o/Product2', 'priceBooks /o/Pricebook2'] };
test('every sidebar entry opens a page', () => {
  assert.deepEqual(shape(liveNavigation(navigation, all, true)), [
    'home /',
    { sales: ['salesHome /sales', 'leads /o/Lead', 'contacts /o/Contact', 'accounts /o/Account', 'opportunities /o/Opportunity', 'quotes /o/Quote', 'campaigns /o/Campaign', 'products /o/Product2', 'priceBooks /o/Pricebook2', 'forecasts /forecasts', 'reports /analytics/reports', 'dashboards /analytics/dashboards'] },
    { service: ['serviceHome /service', 'contacts /o/Contact', 'accounts /o/Account'] },
    { marketing: ['marketingHome /marketing', 'campaigns /o/Campaign', 'contacts /o/Contact', 'leads /o/Lead', 'listEmails /list-emails', 'reports /analytics/reports', 'dashboards /analytics/dashboards'] },
    { settings: ['settingsHome /settings', commerce, { automation: ['flows /setup/flows', 'workflowRules /setup/workflow-rules', 'outboundMessages /setup/outbound-messages', 'assignmentRules /setup/assignment-rules'] }, 'setup /setup', 'recycleBin /recycle-bin'] },
  ]);
});
test('Automation and Setup need access to Setup', () => {
  assert.deepEqual(shape(area(liveNavigation(navigation, all, false), 'settings').children!), ['settingsHome /settings', commerce, 'recycleBin /recycle-bin']);
});
test('objects the user cannot query are left out', () => {
  const areas = liveNavigation(navigation, [object('Account'), object('Lead', false)], false);
  assert.deepEqual([...new Set(flatten(areas).filter(i => i.object).map(i => i.object))], ['Account']);
  assert.equal(flatten(areas).some(i => i.key === 'forecasts'), false);
  assert.deepEqual(areas.map(i => i.key), ['home', 'sales', 'service', 'marketing', 'settings']);
  assert.deepEqual(shape(area(areas, 'settings').children!), ['settingsHome /settings', 'recycleBin /recycle-bin']);
});
test('custom objects follow Sales, sorted by plural label', () => {
  const items = liveNavigation(navigation, [object('Zebra__c'), object('Alpha__c'), object('Hidden__c', false)], false);
  const last = area(items, 'sales').children!.at(-1)!;
  assert.equal(last.key, 'objects');
  assert.deepEqual(last.children?.map(i => i.object), ['Alpha__c', 'Zebra__c']);
});

test('one entry of an area is current on Home, list email, Forecasts and Setup pages', () => {
  const areas = liveNavigation(navigation, all, true);
  for (const [path, where, key] of [['/', 'home', 'home'], ['/sales', 'sales', 'salesHome'], ['/service', 'service', 'serviceHome'], ['/marketing', 'marketing', 'marketingHome'], ['/settings', 'settings', 'settingsHome'], ['/list-emails', 'marketing', 'listEmails'], ['/list-emails/1', 'marketing', 'listEmails'], ['/forecasts', 'sales', 'forecasts'],
    ['/setup', 'settings', 'setup'], ['/setup/territories', 'settings', 'setup'], ['/setup/flows', 'settings', 'flows'], ['/setup/flows/Mine', 'settings', 'flows'],
    ['/setup/flow-failures', 'settings', 'setup'], ['/recycle-bin', 'settings', 'recycleBin'], ['/setup/workflow-rules', 'settings', 'workflowRules'], ['/setup/assignment-rules/1', 'settings', 'assignmentRules']] as const) {
    assert.deepEqual(flatten([area(areas, where)]).filter(i => isCurrentNavigation(i, path)).map(i => i.key), [key], path);
    assert.equal(areaFor(areas, '', path), where, path);
  }
});
test('every area with a menu starts with its home page, whatever the person can open', () => {
  for (const a of liveNavigation(navigation, [], false).filter(i => i.children)) assert.equal(a.children![0]!.key, `${a.key}Home`);
});
test('no page is listed twice in one area', () => {
  for (const a of liveNavigation(navigation, all, true)) {
    const paths = flatten([a]).flatMap(i => i.path ?? []);
    assert.equal(new Set(paths).size, paths.length, a.key);
  }
});
test('a page selects its area, and one in several menus keeps the area in use', () => {
  const areas = liveNavigation(navigation, [...all, object('Thing__c')], true);
  assert.equal(areaFor(areas, '', '/o/Contact'), 'sales');
  for (const used of ['sales', 'service', 'marketing']) assert.equal(areaFor(areas, used, '/o/Contact'), used);
  assert.equal(areaFor(areas, 'marketing', '/o/Opportunity'), 'sales');
  assert.equal(areaFor(areas, 'service', '/o/Thing__c'), 'sales');
  assert.equal(areaFor(areas, 'marketing', '/'), 'home');
});
test('a page in no menu keeps the area, but not Home', () => {
  const areas = liveNavigation(navigation, all, true);
  assert.equal(areaFor(areas, 'marketing', '/search'), 'marketing');
  assert.equal(areaFor(areas, 'home', '/search'), '');
  assert.equal(areaFor(areas, 'unknown', '/search'), '');
});

test('analytics routes resolve lists and saved report runs as pages of their own', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const frame = {}, reports = {}, dashboards = {}, report = {};
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ frame, reports, dashboards, report }) });
  await router.push('/analytics');
  assert.equal(router.currentRoute.value.path, '/analytics/reports');
  for (const [path, component] of [['/analytics/reports', reports], ['/analytics/dashboards', dashboards], ['/analytics/reports/00O1', report]] as const) {
    const matched = router.resolve(path).matched;
    assert.equal(matched.at(-2)?.components?.default, frame);
    assert.equal(matched.at(-1)?.components?.default, component);
  }
});

test('Reports and Dashboards are each current on their own pages only', () => {
  const menu = area(liveNavigation(navigation, [], false), 'sales').children!;
  const current = (path: string) => menu.filter(i => isCurrentNavigation(i, path)).map(i => i.key);
  for (const kind of ['reports', 'dashboards']) for (const rest of ['', '/new', '/x', '/x/edit']) assert.deepEqual(current(`/analytics/${kind}${rest}`), [kind]);
  assert.deepEqual(current('/analytics/reports-other'), []);
});

test('report creation and editing resolve to the builder', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const builder = {};
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ reportBuilder: builder }) });
  for (const path of ['/analytics/reports/new', '/analytics/reports/r/edit']) assert.equal(router.resolve(path).matched.at(-1)?.components?.default, builder);
});
