import { expect } from '@playwright/test';
import { test, signIn, save, remove, api, openFresh } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

test('connected/admin', async ({ page, users }) => {
  const name = `Browser ${process.env.CANDIDATE_RUN_ID}`;
  await signIn(page, users.admin, '#/o/Account/new');
  await page.getByLabel('Name', { exact: true }).fill(name);
  await page.locator('input[data-field=Compat_Text__c]').fill('Canonical value');
  await save(page);
  const record = page.url();
  await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
  await page.getByRole('dialog', { name, exact: true }).getByRole('link', { name: 'Edit', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Edit record Account', exact: true });
  await expect(form.locator('input[data-field=Compat_Text__c]')).toHaveValue('Canonical value');
  await form.getByLabel('Name', { exact: true }).fill(name + ' edited');
  await save(page);
  await expect(page.getByRole('dialog', { name: name + ' edited', exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('dialog', { name: name + ' edited', exact: true })).toBeVisible();
  await remove(page);
  await page.goto(record);
  await expect(page.getByRole('dialog', { name: 'Page not found', exact: true })).toBeVisible();
});
test('invalid session displays an error without entering records', async ({ page }) => {
  await page.goto('/#/o/Account');
  await expect(page).toHaveURL(/#\/signed-out/);
  await expect(page.locator('table, form')).toHaveCount(0);
});
for (const mutation of ['save', 'delete']) test(`a failed refresh after ${mutation} cannot leave a stale actionable record`, async ({ page, request, users }) => {
  const name = `Refresh failure ${mutation} ${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
  await signIn(page, users.admin, `#/r/Account/${id}`);
  // Inject the readback failure only after initial record and related reads finish.
  const detail = page.getByRole('dialog', { name, exact: true });
  await expect(detail).toBeVisible();
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  if (mutation === 'save') {
    await detail.getByRole('link', { name: 'Edit', exact: true }).click();
    const form = page.getByRole('dialog', { name: 'Edit record Account', exact: true });
    await form.getByLabel('Name', { exact: true }).fill(name + ' updated');
    await page.route(`**/sobjects/Account/${id}`, route => route.request().method() === 'GET' ? route.abort('failed') : route.continue());
    await form.getByRole('button', { name: 'Save', exact: true }).click();
    // The edit closes to the detail, whose failed readback shows an error instead of the stale record.
    await expect(form).toBeHidden();
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(detail).toBeHidden();
    await page.unroute(`**/sobjects/Account/${id}`);
    await page.getByRole('alert').getByRole('button').click();
    await expect(page.getByRole('dialog', { name: name + ' updated', exact: true })).toBeVisible();
  } else {
    await page.route('**/query?*', route => route.abort('failed'));
    await remove(page);
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page.locator('tbody tr')).toHaveCount(0);
    await page.unroute('**/query?*');
    await page.getByRole('alert').getByRole('button').click();
    await expect(page.getByRole('alert')).toHaveCount(0);
  }
  if (mutation === 'save') await api(request, `sobjects/Account/${id}`, 'DELETE');
});
test('connected/restricted', async ({ page, request, users }) => {
  const name = `p36-restricted-${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name, Compat_Text__c: 'private value' })).json();
  await signIn(page, users.restricted, `#/r/Account/${id}/edit`);
  await expect(page.getByRole('dialog', { name: 'Edit record Account', exact: true })).toBeVisible();
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(page.locator('[data-field=Compat_Text__c]')).toHaveCount(0);
  await expect(page.locator('main')).not.toContainText('private value');
  await page.getByLabel('Name', { exact: true }).fill(name + ' edited');
  await save(page);
  expect((await api(request, `sobjects/Account/${id}`)).Compat_Text__c).toBe('private value');
});
test('connected/other-tenant', async ({ page, request, users }) => {
  const name = `p36-other-${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
  await signIn(page, users.other, '#/o/Account');
  await expect(page.getByRole('link', { name, exact: true })).toHaveCount(0);
  await page.goto(`/#/r/Account/${id}`);
  await expect(page.getByRole('dialog', { name: 'Page not found', exact: true })).toBeVisible();
});
test('connected/locales', async ({ page, users }) => {
  await signIn(page, users.admin);
  for (const [code, lang, dir] of [['en_US', 'en-US', 'ltr'], ['fr', 'fr', 'ltr'], ['de', 'de', 'ltr'], ['pt_BR', 'pt-BR', 'ltr'], ['iw', 'he', 'rtl']]) {
    await page.locator('.p-preferences select').first().selectOption(code);
    await expect(page.locator('html')).toHaveAttribute('lang', lang);
    await expect(page.locator('html')).toHaveAttribute('dir', dir);
  }
});
test('connected/token-boundary', async ({ page, context, users }) => {
  await signIn(page, users.admin);
  await page.reload();
  await expect(page.locator('nav')).toBeVisible();
  const storage = await page.evaluate(() => ({ local: { ...localStorage }, session: { ...sessionStorage }, cookie: document.cookie }));
  expect(Object.keys(storage.local).every(key => ['salescompel.locale', 'salescompel.theme'].includes(key))).toBe(true);
  expect(storage.session).toEqual({});
  expect(storage.cookie).not.toMatch(/refresh|session/i);
  const cookies = await context.cookies();
  expect(cookies.some(c => c.path === '/candidate/session' && c.httpOnly && c.secure && c.sameSite === 'Strict')).toBe(true);
  await page.locator('.p-sidebar-bottom button').click();
  await page.goto('/#/');
  await expect(page).toHaveURL(/#\/signed-out/);
});
// Record detail, create and edit are modals over the page they came from (docs/ui-ux.md, "Modals").
test('deep link to edit opens over the record detail and its list; X returns to the detail', async ({ page, request, users }) => {
  const name = `Deep edit ${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
  await signIn(page, users.admin, `#/r/Account/${id}/edit`);
  const form = page.getByRole('dialog', { name: 'Edit record Account', exact: true });
  const detail = page.getByRole('dialog', { name, exact: true });
  await expect(form).toBeVisible();
  await expect(detail).toBeVisible();
  await expect(page.locator('main h1')).toHaveText('Accounts');
  await form.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(form).toBeHidden();
  await expect(detail).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`#/r/Account/${id}$`));
});
test('create from the list opens the new record over the list, and the list shows it after X', async ({ page, request, users }) => {
  // Sorts first by name, so the new row is on the list's first page.
  const name = `0-create-${process.env.CANDIDATE_RUN_ID}`;
  await signIn(page, users.admin, '#/o/Account');
  await page.getByRole('link', { name: 'New record', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Create record Account', exact: true });
  await form.getByLabel('Name', { exact: true }).fill(name);
  await save(page);
  const detail = page.getByRole('dialog', { name, exact: true });
  await expect(form).toBeHidden();
  await expect(detail).toBeVisible();
  await expect(page.locator('main h1')).toHaveText('Accounts');
  const id = page.url().split('/').at(-1)!;
  await detail.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(detail).toBeHidden();
  await expect(page).toHaveURL(/#\/o\/Account$/);
  await expect(page.getByRole('link', { name, exact: true })).toBeVisible();
  await api(request, `sobjects/Account/${id}`, 'DELETE');
});
test('browser Back on a dirty edit asks first; Keep editing keeps the typed value', async ({ page, request, users }) => {
  const name = `Dirty back ${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
  await signIn(page, users.admin, `#/r/Account/${id}`);
  await page.getByRole('dialog', { name, exact: true }).getByRole('link', { name: 'Edit', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Edit record Account', exact: true });
  const field = form.getByLabel('Name', { exact: true });
  await expect(field).toHaveValue(name);
  await field.fill(name + ' typed');
  await page.goBack({ waitUntil: 'commit' });
  const leave = page.getByRole('dialog', { name: 'Unsaved changes', exact: true });
  await expect(leave).toBeVisible();
  await leave.getByRole('button', { name: 'Keep editing', exact: true }).click();
  await expect(leave).toBeHidden();
  await expect(form).toBeVisible();
  await expect(field).toHaveValue(name + ' typed');
  await expect(page).toHaveURL(new RegExp(`#/r/Account/${id}/edit$`));
});
test('create from a detail returns to that detail, whose related list shows the new record', async ({ page, request, users }) => {
  const name = `Create from detail ${process.env.CANDIDATE_RUN_ID}`;
  const contact = `${name} contact`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
  await signIn(page, users.admin, `#/r/Account/${id}`);
  const detail = page.getByRole('dialog', { name, exact: true });
  const contacts = detail.locator('section.p-panel').filter({ has: page.getByRole('heading', { name: 'Contacts', exact: true }) });
  await contacts.getByRole('link', { name: 'New record', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Create record Contact', exact: true });
  await expect(form.locator('input[data-field=AccountId]')).toHaveValue(id);
  await form.locator('input[data-field=LastName]').fill(contact);
  await save(page);
  await expect(form).toBeHidden();
  await expect(detail).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`#/r/Account/${id}$`));
  await expect(contacts.getByRole('link', { name: contact, exact: true })).toBeVisible();
  const created = await api(request, `query?q=${encodeURIComponent(`SELECT Id FROM Contact WHERE AccountId = '${id}'`)}`);
  for (const row of created.records) await api(request, `sobjects/Contact/${row.Id}`, 'DELETE');
});
test('closing a record keeps the list as it was: sort order and scroll position', async ({ page, users }) => {
  await page.setViewportSize({ width: 1280, height: 400 });
  await signIn(page, users.admin, '#/o/Account');
  const header = page.getByRole('columnheader').first();
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await header.getByRole('button').click();
  await expect(header).toHaveAttribute('aria-sort', 'descending');
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  const view = await page.getByRole('combobox', { name: 'List view', exact: true }).inputValue();
  await page.evaluate(() => window.scrollTo(0, 300));
  const link = page.locator('main tbody a[href^="#/r/Account/"]').nth(8);
  await link.scrollIntoViewIfNeeded();
  const scrolled = await page.evaluate(() => window.scrollY);
  expect(scrolled).toBeGreaterThan(0);
  await link.click();
  const detail = page.getByRole('dialog');
  await expect(detail).toBeVisible();
  await detail.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(header).toHaveAttribute('aria-sort', 'descending');
  await expect(page.getByRole('combobox', { name: 'List view', exact: true })).toHaveValue(view);
  expect(await page.evaluate(() => window.scrollY)).toBe(scrolled);
  // Focus returns to the row link that opened the record (docs/ui-ux.md, "Modals").
  await expect(link).toBeFocused();
});
