import { test, expect } from '@playwright/test';
const id = '001000000000001AAA';
test('record modal: sections, related links, dialog focus trap, cancellation, deletion and a not-found modal', async ({ page }) => {
  let removed = false;
  await page.route('**/candidate/session/token', route => route.fulfill({ json: { accessToken: 'mock', expiresIn: 300, user: { id: 'u', language: 'en_US' } } }));
  await page.route('**/services/data/v65.0/**', async route => {
    const url = decodeURIComponent(route.request().url());
    let json: unknown;
    if (route.request().method() === 'DELETE') { removed = true; await route.fulfill({ status: 204 }); return; }
    if (url.endsWith('/sobjects')) json = { sobjects: [{ name: 'Thing__c', label: 'Thing', labelPlural: 'Things', queryable: true }, { name: 'Child__c', label: 'Child', labelPlural: 'Children', queryable: true }] };
    else if (url.endsWith('/describe/layouts')) json = { layouts: [{ detailLayoutSections: [{ heading: 'Details', useHeading: true, columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }] }] }], relatedLists: [{ name: 'Children', label: 'Children', sobject: 'Child__c', field: 'Parent__c', columns: [{ name: 'Name', label: 'Name' }], sort: [{ column: 'Name', ascending: true }], limitRows: 5 }] }] };
    else if (url.endsWith('/describe')) json = { name: url.includes('/Child__c/') ? 'Child__c' : 'Thing__c', updateable: true, deletable: true, createable: true, fields: [{ name: 'Name', label: 'Name', nameField: true, type: 'string' }, { name: 'Parent__c', type: 'reference' }] };
    else if (url.endsWith('/storedFields')) json = { storedFields: [] };
    else if (url.includes('FROM Organization')) json = { records: [{ DefaultCurrencyIsoCode: 'USD' }] };
    else if (url.includes('/query')) json = { records: [{ Id: '003000000000001AAA', Name: 'Child sample' }] };
    else if (url.endsWith('404000000000000AAA')) { await route.fulfill({ status: 404, json: [{ errorCode: 'NOT_FOUND' }] }); return; }
    else json = { Id: id, Name: 'Example record' };
    await route.fulfill({ json });
  });
  await page.goto(`/#/r/Thing__c/${id}`);
  const record = page.getByRole('dialog', { name: 'Example record', exact: true });
  await expect(record).toBeVisible();
  const heading = record.getByRole('button', { name: 'Details' });
  await heading.click(); await expect(heading).toHaveAttribute('aria-expanded', 'false');
  await heading.click(); await expect(heading).toHaveAttribute('aria-expanded', 'true');
  await expect(record.getByRole('link', { name: 'View all' })).toHaveAttribute('href', `#/r/Thing__c/${id}/related/Children`);
  await expect(record.getByRole('link', { name: 'New record', exact: true })).toHaveAttribute('href', `#/o/Child__c/new?parent=Parent__c:${id}`);
  // A page link closes the record modal.
  await record.getByRole('link', { name: 'View all' }).click();
  await expect(record).toBeHidden();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Children');
  await expect(page.getByRole('link', { name: 'Child sample' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to record' }).click();
  await expect(record).toBeVisible();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Children');
  const remove = record.getByRole('button', { name: 'Delete record', exact: true });
  const confirmation = page.getByRole('dialog', { name: 'Delete record', exact: true });
  await remove.click(); await expect(confirmation).toBeVisible(); await expect(confirmation.getByRole('button', { name: 'Cancel', exact: true })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(confirmation.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(confirmation.getByRole('button', { name: 'Confirm delete' })).toBeFocused();
  await page.keyboard.press('Tab'); await expect(confirmation.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
  await page.keyboard.press('Tab'); await expect(confirmation.getByRole('button', { name: 'Cancel', exact: true })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(confirmation).not.toBeVisible(); await expect(remove).toBeFocused(); expect(removed).toBe(false);
  // Delete closes to the page underneath: here the related list the record was opened from.
  await remove.click(); await confirmation.getByRole('button', { name: 'Confirm delete' }).click(); await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}/related/Children$`)); expect(removed).toBe(true);
  await expect(record).toBeHidden();
  await page.goto('/#/r/Thing__c/404000000000000AAA');
  const missing = page.getByRole('dialog', { name: 'Page not found', exact: true });
  await expect(missing).toBeVisible(); await expect(missing).toContainText('This page is unavailable.');
  await expect(missing).not.toContainText('Example record');
  await page.goto('/#/unknown'); await expect(missing).toBeHidden(); await expect(page.getByRole('heading', { level: 1 })).toHaveText('Page not found');
});
