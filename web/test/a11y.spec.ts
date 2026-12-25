import AxeBuilder from '@axe-core/playwright';
import { test, expect, type Page } from '@playwright/test';
import { homeApi } from './home-mock.ts';

const id = '001000000000001AAA';
const object = { name: 'Thing__c', label: 'Thing', labelPlural: 'Things', queryable: true, createable: true, updateable: true, deletable: true };
const fields = [
  { name: 'Id', label: 'ID', type: 'id', nillable: false },
  { name: 'Name', label: 'Name', type: 'string', nameField: true, nillable: false, createable: true, updateable: true },
  { name: 'Email__c', label: 'Email', type: 'email', nillable: true, createable: true, updateable: true },
];
const sections = [{ heading: 'Details', useHeading: true, columns: 2, layoutRows: [{ layoutItems: fields.map(f => ({ layoutComponents: [{ type: 'Field', value: f.name }] })) }] }];
async function publicApi(page: Page, language: string) {
  await page.route('**/candidate/session/token', route => route.fulfill({ json: {
    accessToken: 'synthetic-test-token', expiresIn: 300,
    user: { id: 'u', name: 'Test user', username: 'test@example.invalid', language, locale: language, timeZone: 'UTC' },
  } }));
  await page.route('**/services/data/v65.0/**', async route => {
    const url = decodeURIComponent(route.request().url());
    let json: unknown;
    if (url.endsWith('/sobjects')) json = { sobjects: [object] };
    else if (url.endsWith('/describe/layouts')) json = { layouts: [{ detailLayoutSections: sections, editLayoutSections: sections, relatedLists: [
      { name: 'Children', label: 'Children', sobject: object.name, field: 'Parent__c', columns: [{ name: 'Name', label: 'Name' }], sort: [{ column: 'Name', ascending: true }], limitRows: 5 },
    ] }] };
    else if (url.endsWith('/describe')) json = { ...object, fields };
    else if (url.endsWith('/storedFields')) json = { storedFields: [] };
    else if (url.includes('FROM Organization')) json = { records: [{ DefaultCurrencyIsoCode: 'USD' }] };
    else if (url.includes('/query')) json = { records: [{ Id: id, Name: 'Example record', Email__c: 'test@example.invalid' }] };
    else json = { Id: id, Name: 'Example record', Email__c: 'test@example.invalid' };
    await route.fulfill({ json });
  });
}
// Record, form and edit open as modals over a page (docs/ui-ux.md, "Modals").
const modals = new Set(['record', 'form', 'edit']);
// Each has its own data, so that every card and chart is scanned.
const homes = [['home', '/'], ['sales-home', '/sales'], ['service-home', '/service'], ['marketing-home', '/marketing'], ['settings-home', '/settings']] as const;
const pages = [
  ...homes, ['list', '/o/Thing__c'], ['record', `/r/Thing__c/${id}`],
  ['form', '/o/Thing__c/new'], ['edit', `/r/Thing__c/${id}/edit`],
  ['related', `/r/Thing__c/${id}/related/Children`],
  ['signed-out', '/signed-out'], ['not-found', '/missing'],
] as const;
for (const theme of ['light', 'dark']) for (const language of ['en_US', 'iw']) {
  for (const [name, path] of pages) {
    test(`${name}: ${theme}, ${language}`, async ({ page }, testInfo) => {
      await page.addInitScript(({ theme, language }) => {
        localStorage.setItem('salescompel.theme', theme);
        localStorage.setItem('salescompel.locale', language);
      }, { theme, language });
      if (homes.some(([home]) => home === name)) await homeApi(page, { language }); else await publicApi(page, language);
      await page.goto(`/#${path}`);
      await expect(page.locator('main h1')).toBeVisible();
      await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
      await expect(page.locator('html')).toHaveAttribute('dir', language === 'iw' ? 'rtl' : 'ltr');
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      // Open the Sales menu, so its entries and the groups in it are scanned as well.
      // With a modal open the navigation is inert behind it, so the scan covers the open dialog instead.
      if (modals.has(name)) await expect(page.getByRole('dialog').last()).toBeVisible();
      else if (name !== 'signed-out') await page.locator('#app-nav button[aria-controls="app-nav-menu"]').first().click();
      const results = await new AxeBuilder({ page }).analyze();
      const failures = results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
      await testInfo.attach('axe-results', { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
      await page.screenshot({ path: testInfo.outputPath(`${name}-${theme}-${language}.png`), fullPage: true });
      expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
    });
  }
}

for (const language of ['en_US', 'iw']) {
  test(`home with the sidebar hidden passes axe: ${language}`, async ({ page }) => {
    await page.addInitScript(language => {
      localStorage.setItem('salescompel.sidebar', 'collapsed');
      localStorage.setItem('salescompel.locale', language);
    }, language);
    await publicApi(page, language);
    await page.goto('/#/');
    await expect(page.locator('main h1')).toBeVisible();
    await expect(page.locator('#app-nav')).toBeHidden();
    await expect(page.getByRole('button', { name: /^(Show navigation|הצגת הניווט)$/ })).toBeVisible();
    const failures = (await new AxeBuilder({ page }).analyze()).violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  });
}

test('an open record dialog and the edit form dialog over it pass axe', async ({ page }, testInfo) => {
  await publicApi(page, 'en_US');
  await page.goto(`/#/r/Thing__c/${id}`);
  const record = page.getByRole('dialog', { name: 'Example record', exact: true });
  await expect(record).toBeVisible();
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  const scan = async (label: string) => {
    const results = await new AxeBuilder({ page }).analyze();
    await testInfo.attach(`axe-${label}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
    const failures = results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  };
  await scan('record-dialog');
  await record.getByRole('link', { name: 'Edit', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Edit record Thing', exact: true });
  await expect(form.getByRole('textbox', { name: 'Name', exact: true })).toHaveValue('Example record');
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  await scan('form-dialog');
});

// Without a shared style a drop-down shrinks to the browser's default size.
test('drop-downs match the buttons and inputs beside them', async ({ page }) => {
  await publicApi(page, 'en_US');
  const view = { id: '00B000000000001AAA', label: 'All Things', developerName: 'All', builtin: 'All', ownedByMe: false, visibility: 'Everyone', columns: ['Name'], filters: [] };
  await page.route('**/listviews', route => route.fulfill({ json: { listviews: [view] } }));
  await page.route('**/listviews/*/describe', route => route.fulfill({ json: { columns: [{ fieldNameOrPath: 'Name', hidden: false, sortable: true }] } }));
  await page.goto('/#/o/Thing__c');
  const picker = page.getByLabel('List view', { exact: true });
  await expect(picker).toBeEnabled();
  const select = (await picker.boundingBox())!;
  const button = (await page.getByRole('button', { name: 'New view', exact: true }).boundingBox())!;
  expect(Math.abs(select.height - button.height)).toBeLessThanOrEqual(1);
  expect(Math.abs(select.y - button.y)).toBeLessThanOrEqual(1);
  // The header's search keeps its own, lower height.
  const type = (await page.locator('.global-search select').boundingBox())!;
  const search = (await page.locator('.global-search input').boundingBox())!;
  expect([type.height, type.y]).toEqual([search.height, search.y]);
});

test('the report filters line up and follow the dark theme', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('salescompel.theme', 'dark'));
  await publicApi(page, 'en_US');
  await page.goto('/#/analytics/reports');
  const filters = page.locator('.analytics-filters');
  const input = filters.locator('input');
  await expect(input).toBeVisible();
  const top = async (index: number) => (await filters.locator('label').nth(index).boundingBox())!.y;
  expect(Math.abs(await top(0) - await top(1))).toBeLessThanOrEqual(1);
  const background = (e: Element) => getComputedStyle(e).backgroundColor;
  expect(await input.evaluate(background)).toBe(await filters.locator('select').evaluate(background));
});

for (const theme of ['light', 'dark']) test(`Reports and Dashboards are separate pages with a real new button: ${theme}`, async ({ page }) => {
  await page.addInitScript(theme => localStorage.setItem('salescompel.theme', theme), theme);
  await publicApi(page, 'en_US');
  await page.route('**/analytics/permissions', route => route.fulfill({ json: { createCustomizeDashboards: true } }));
  await page.goto('/#/analytics/reports');
  const menu = page.locator('#app-nav-menu'), main = page.locator('main');
  for (const [name, other, create] of [['Dashboards', 'Reports', 'New dashboard'], ['Reports', 'Dashboards', 'New report']]) {
    await menu.getByRole('link', { name, exact: true }).click();
    await expect(page.getByRole('heading', { level: 1, name, exact: true })).toBeVisible();
    await expect(menu.getByRole('link', { name, exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(menu.getByRole('link', { name: other, exact: true })).not.toHaveAttribute('aria-current');
    await expect(main.getByRole('link', { name: other, exact: true })).toHaveCount(0);
    await expect(main.getByRole('link', { name: create, exact: true })).toHaveClass(/p-primary/);
    const failures = (await new AxeBuilder({ page }).analyze()).violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  }
});

test('the menu buttons look like the other header buttons in the light theme', async ({ page }) => {
  await page.addInitScript(() => { localStorage.setItem('salescompel.theme', 'light'); localStorage.setItem('salescompel.sidebar', 'collapsed'); });
  await publicApi(page, 'en_US');
  await page.goto('/#/');
  const look = (e: Element) => { const s = getComputedStyle(e); return [s.backgroundColor, s.color, s.borderTopColor, e.getBoundingClientRect().height]; };
  const expected = await page.locator('.header-control').first().evaluate(look);
  for (const [name, width] of [['Show navigation', 1280], ['Open navigation', 600]] as const) {
    await page.setViewportSize({ width, height: 800 });
    const button = page.getByRole('button', { name, exact: true });
    await expect(button).toBeVisible();
    expect(await button.evaluate(look)).toEqual(expected);
    await button.hover();
    expect((await button.evaluate(look))[0]).toBe('rgb(51, 51, 51)');
    await page.mouse.move(0, 700);
  }
});
