import { test, expect } from '@playwright/test';
const id = '001000000000001AAA';
test('layout forms, field errors and focus, dirty navigation including reuse, cancel, save and beforeunload', async ({ page }) => {
  const writes: { method: string; body: unknown }[] = [];
  let reject = true;
  let errorFields = ['Name', 'Parent__c'];
  await page.route('**/candidate/session/token', route => route.fulfill({ json: { accessToken: 'mock', expiresIn: 300, user: { id: 'u', language: 'en_US' } } }));
  await page.route('**/services/data/v65.0/**', async route => {
    const url = decodeURIComponent(route.request().url());
    if (['POST', 'PATCH'].includes(route.request().method())) {
      writes.push({ method: route.request().method(), body: route.request().postDataJSON() });
      if (reject) { await route.fulfill({ status: 400, json: [{ errorCode: 'INVALID_FIELD', fields: errorFields }] }); return; }
      await route.fulfill(route.request().method() === 'POST' ? { json: { id } } : { status: 204 }); return;
    }
    let json: unknown;
    if (url.endsWith('/sobjects')) json = { sobjects: [{ name: 'Thing__c', label: 'Thing', labelPlural: 'Things', queryable: true, createable: true }] };
    else if (url.endsWith('/describe/layouts')) json = { layouts: [{ detailLayoutSections: [], editLayoutSections: [{ heading: 'Form details', useHeading: true, columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: ['Name', 'Parent__c', 'OwnerId', 'Locked', 'Secret'].map(value => ({ type: 'Field', value })) }] }] }] }] };
    else if (url.endsWith('/describe')) json = { name: 'Thing__c', createable: true, fields: [
      { name: 'Name', label: 'Name', type: 'string', nillable: false, createable: true, updateable: true, length: 80 },
      { name: 'Parent__c', label: 'Parent', type: 'reference', referenceTo: ['Thing__c'], nillable: true, createable: true, updateable: true },
      { name: 'OwnerId', label: 'Owner', type: 'reference', defaultedOnCreate: true, nillable: false, createable: true, updateable: true },
      { name: 'Locked', label: 'Read only', type: 'string', createable: false, updateable: false },
    ] };
    else if (url.includes('FROM Organization')) json = { records: [{ DefaultCurrencyIsoCode: 'EUR' }] };
    else if (url.includes('/query')) json = { records: [] };
    else if (url.endsWith('/storedFields')) json = { storedFields: [] };
    else json = { Id: id, Name: 'Original', Locked: 'Protected', OwnerId: id };
    await route.fulfill({ json });
  });
  await page.goto('/#/');
  await page.getByRole('link', { name: 'Things', exact: true }).first().click();
  await page.getByRole('link', { name: 'New record', exact: true }).click();
  const name = page.getByRole('textbox', { name: 'Name', exact: true });
  await expect(name).toBeVisible(); await expect(name).toHaveAttribute('required', '');
  await expect(page.getByLabel('Owner', { exact: true })).not.toHaveAttribute('required', '');
  await expect(page.getByText('Secret', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('textbox', { name: 'Read only', exact: true })).toHaveCount(0);
  // No changes: cancel returns to the actual prior page without asking.
  await page.getByRole('button', { name: 'Cancel', exact: true }).click(); await expect(page).toHaveURL(/#\/o\/Thing__c$/);
  await page.goto(`/#/o/Thing__c/new?parent=Parent__c:${id}`);
  await expect(page.getByLabel('Parent', { exact: true })).toHaveValue(id);
  await name.fill('Draft'); await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(name).toHaveAttribute('aria-invalid', 'true'); await expect(name).toBeFocused();
  const errorId = await name.getAttribute('aria-describedby'); expect(errorId).toBeTruthy(); await expect(page.locator(`[id="${errorId}"]`)).toContainText('INVALID_FIELD');
  expect(writes[0]).toEqual({ method: 'POST', body: { Name: 'Draft', Parent__c: id } });
  await page.getByRole('link', { name: 'SALESCOMPEL.', exact: true }).first().click();
  const dialog = page.getByRole('dialog'); await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Keep editing' })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(dialog.getByRole('button', { name: 'Discard changes' })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(dialog).not.toBeVisible(); await expect(name).toHaveValue('Draft');
  // A reused form route must guard changes too.
  await page.evaluate(() => { location.hash = '#/o/Thing__c/new?parent=Parent__c:001000000000002AAA'; });
  await expect(dialog).toBeVisible(); await dialog.getByRole('button', { name: 'Keep editing' }).click();
  await expect(page.getByLabel('Parent', { exact: true })).toHaveValue(id);
  const cancelButton = page.getByRole('button', { name: 'Cancel', exact: true });
  await cancelButton.click(); await dialog.getByRole('button', { name: 'Keep editing' }).click(); await expect(cancelButton).toBeFocused();
  await page.getByRole('link', { name: 'SALESCOMPEL.', exact: true }).first().click(); await dialog.getByRole('button', { name: 'Discard changes' }).click(); await expect(page).toHaveURL(/#\/$/);
  // Editing uses PATCH and only changed fields. Successful save leaves without a dirty dialog.
  await page.goto(`/#/r/Thing__c/${id}/edit`); await expect(name).toHaveValue('Original');
  await expect(page.getByLabel('Owner', { exact: true })).toHaveAttribute('required', '');
  await name.fill('Changed');
  const unload = await page.evaluate(() => { const e = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(e); return e.defaultPrevented; }); expect(unload).toBe(true);
  reject = false; await page.getByRole('button', { name: 'Save', exact: true }).click(); await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}$`));
  expect(writes.at(-1)).toEqual({ method: 'PATCH', body: { Name: 'Changed' } });
  await expect(dialog).toHaveCount(0);
  expect(await page.evaluate(() => { const e = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(e); return e.defaultPrevented; })).toBe(false);
  await page.goto('/#/o/Thing__c/new'); await name.fill('Created');
  reject = true; errorFields = [];
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('alert')).toBeFocused(); await expect(page.getByRole('alert')).toContainText('INVALID_FIELD');
  // Cancel on a dirty form uses the same accessible confirmation.
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(dialog).toBeVisible(); await dialog.getByRole('button', { name: 'Keep editing' }).click();
  reject = false;
  await page.getByRole('button', { name: 'Save', exact: true }).click(); await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}$`));
  expect(writes.at(-1)).toEqual({ method: 'POST', body: { Name: 'Created', Parent__c: null } });
});
