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
  await page.goto('/#/settings');
  await page.getByRole('main').getByRole('link', { name: 'Things', exact: true }).click();
  await page.getByRole('link', { name: 'New record', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Create record Thing__c', exact: true });
  const name = form.getByRole('textbox', { name: 'Name', exact: true });
  await expect(name).toBeVisible(); await expect(name).toHaveAttribute('required', '');
  await expect(form.getByLabel('Owner', { exact: true })).not.toHaveAttribute('required', '');
  await expect(form.getByText('Secret', { exact: true })).toHaveCount(0);
  await expect(form.getByRole('textbox', { name: 'Read only', exact: true })).toHaveCount(0);
  // No changes: cancel returns to the page underneath without asking.
  await form.getByRole('button', { name: 'Cancel', exact: true }).click(); await expect(page).toHaveURL(/#\/o\/Thing__c$/);
  await expect(form).toBeHidden();
  await page.goto(`/#/o/Thing__c/new?parent=Parent__c:${id}`);
  await expect(form.getByLabel('Parent', { exact: true })).toHaveValue(id);
  await name.fill('Draft'); await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(name).toHaveAttribute('aria-invalid', 'true'); await expect(name).toBeFocused();
  const errorId = await name.getAttribute('aria-describedby'); expect(errorId).toBeTruthy(); await expect(page.locator(`[id="${errorId}"]`)).toContainText('A field in this request is not available.');
  expect(writes[0]).toEqual({ method: 'POST', body: { Name: 'Draft', Parent__c: id } });
  // In-app navigation with unsaved changes asks through the discard confirmation (the page behind the modal is inert).
  await page.evaluate(() => { location.hash = '#/'; });
  const dialog = page.getByRole('dialog', { name: 'Unsaved changes', exact: true }); await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Keep editing' })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(dialog.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(dialog.getByRole('button', { name: 'Discard changes' })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(dialog).not.toBeVisible(); await expect(name).toHaveValue('Draft');
  await expect(page).toHaveURL(new RegExp(`#/o/Thing__c/new\\?parent=Parent__c:${id}$`));
  // A reused form route must guard changes too.
  await page.evaluate(() => { location.hash = '#/o/Thing__c/new?parent=Parent__c:001000000000002AAA'; });
  await expect(dialog).toBeVisible(); await dialog.getByRole('button', { name: 'Keep editing' }).click();
  await expect(form.getByLabel('Parent', { exact: true })).toHaveValue(id);
  // The X asks too; Keep editing returns focus to it.
  const x = form.getByRole('button', { name: 'Close', exact: true });
  await x.click(); await dialog.getByRole('button', { name: 'Keep editing' }).click(); await expect(x).toBeFocused();
  await page.evaluate(() => { location.hash = '#/'; }); await dialog.getByRole('button', { name: 'Discard changes' }).click(); await expect(page).toHaveURL(/#\/$/);
  await expect(form).toBeHidden();
  // Editing uses PATCH and only changed fields. Successful save returns to the detail without a dirty dialog.
  await page.goto('about:blank'); await page.goto(`/#/r/Thing__c/${id}/edit`);
  const edit = page.getByRole('dialog', { name: 'Edit record Thing__c', exact: true });
  const editName = edit.getByRole('textbox', { name: 'Name', exact: true });
  await expect(editName).toHaveValue('Original');
  await expect(edit.getByLabel('Owner', { exact: true })).toHaveAttribute('required', '');
  await editName.fill('Changed');
  const unload = await page.evaluate(() => { const e = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(e); return e.defaultPrevented; }); expect(unload).toBe(true);
  reject = false; await edit.getByRole('button', { name: 'Save', exact: true }).click(); await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}$`));
  expect(writes.at(-1)).toEqual({ method: 'PATCH', body: { Name: 'Changed' } });
  await expect(edit).toBeHidden(); await expect(dialog).toHaveCount(0);
  // The describe names no name field, so the detail is titled by its object.
  await expect(page.getByRole('dialog', { name: 'Thing__c', exact: true })).toBeVisible();
  expect(await page.evaluate(() => { const e = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(e); return e.defaultPrevented; })).toBe(false);
  // Created over the detail: a save error stays inside the form modal, focused in its alert.
  await page.goto('/#/o/Thing__c/new'); await name.fill('Created');
  reject = true; errorFields = [];
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(form.getByRole('alert')).toBeFocused(); await expect(form.getByRole('alert')).toContainText('A field in this request is not available.');
  reject = false;
  await form.getByRole('button', { name: 'Save', exact: true }).click(); await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}$`));
  expect(writes.at(-1)).toEqual({ method: 'POST', body: { Name: 'Created', Parent__c: null } });
  await expect(form).toBeHidden();
  // Cancel is a deliberate choice: it discards unsaved changes without asking.
  await page.goto('/#/o/Thing__c/new'); await name.fill('Thrown away');
  await form.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(form).toBeHidden(); await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}$`));
});
test('default-value formulas pre-fill a new record, a cleared value saves null and edit never asks for them', async ({ page }) => {
  const writes: unknown[] = [];
  const asked: string[] = [];
  await page.route('**/candidate/session/token', route => route.fulfill({ json: { accessToken: 'mock', expiresIn: 300, user: { id: 'u', language: 'en_US' } } }));
  await page.route('**/services/data/v65.0/**', async route => {
    const url = decodeURIComponent(route.request().url());
    if (route.request().method() === 'POST') { writes.push(route.request().postDataJSON()); await route.fulfill({ json: { id } }); return; }
    let json: unknown;
    if (url.endsWith('/sobjects')) json = { sobjects: [{ name: 'Thing__c', label: 'Thing', labelPlural: 'Things', queryable: true, createable: true }] };
    else if (url.endsWith('/describe/layouts')) json = { layouts: [{ detailLayoutSections: [], editLayoutSections: [{ heading: 'Form details', useHeading: true, columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: ['Name', 'Code__c'].map(value => ({ type: 'Field', value })) }] }] }] }] };
    else if (url.endsWith('/describe')) json = { name: 'Thing__c', createable: true, fields: [
      { name: 'Name', label: 'Name', type: 'string', nillable: false, createable: true, updateable: true, length: 80 },
      { name: 'Code__c', label: 'Code', type: 'string', nillable: true, createable: true, updateable: true, length: 80, defaultedOnCreate: true, defaultValueFormula: '"T-" & TEXT(40 + 2)' },
    ] };
    else if (url.includes('FROM Organization')) json = { records: [{ DefaultCurrencyIsoCode: 'EUR' }] };
    else if (url.includes('/query')) json = { records: [] };
    else if (url.endsWith('/storedFields')) json = { storedFields: [] };
    else json = { Id: id, Name: 'Original', Code__c: 'Kept' };
    await route.fulfill({ json });
  });
  // Registered last, so it answers before the catch-all route above.
  await page.route('**/candidate/sobjects/Thing__c/defaultValues', route => {
    asked.push(route.request().method());
    return route.fulfill({ json: { defaultValues: { Code__c: 'T-42' } } });
  });
  await page.goto('/#/settings');
  await page.getByRole('main').getByRole('link', { name: 'Things', exact: true }).click();
  await page.getByRole('link', { name: 'New record', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Create record Thing__c', exact: true });
  const code = form.getByRole('textbox', { name: 'Code', exact: true });
  // The new-record form shows the caller's evaluated default (D64-19).
  await expect(code).toHaveValue('T-42');
  expect(asked).toEqual(['GET']);
  // A cleared default is sent as null, so the server keeps it blank (D64-14).
  await form.getByRole('textbox', { name: 'Name', exact: true }).fill('Created');
  await code.fill('');
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}$`));
  expect(writes).toEqual([{ Name: 'Created', Code__c: null }]);
  // Editing shows the stored value and never asks for defaults.
  await page.goto('about:blank'); await page.goto(`/#/r/Thing__c/${id}/edit`);
  const edit = page.getByRole('dialog', { name: 'Edit record Thing__c', exact: true });
  await expect(edit.getByRole('textbox', { name: 'Code', exact: true })).toHaveValue('Kept');
  expect(asked).toEqual(['GET']);
});
