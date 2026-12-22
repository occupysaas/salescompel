import AxeBuilder from '@axe-core/playwright';
import { test, expect, type Page } from '@playwright/test';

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
const pages = [
  ['home', '/'], ['list', '/o/Thing__c'], ['record', `/r/Thing__c/${id}`],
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
      await publicApi(page, language);
      await page.goto(`/#${path}`);
      await expect(page.locator('main h1')).toBeVisible();
      await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
      await expect(page.locator('html')).toHaveAttribute('dir', language === 'iw' ? 'rtl' : 'ltr');
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      // Include expanded navigation so duplicate links and planned destinations are scanned.
      // With a modal open the navigation is inert behind it, so the scan covers the open dialog instead.
      if (modals.has(name)) await expect(page.getByRole('dialog').last()).toBeVisible();
      else for (const button of await page.locator('.p-nav-group').all()) {
        if (await button.getAttribute('aria-expanded') === 'false') await button.click();
      }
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
