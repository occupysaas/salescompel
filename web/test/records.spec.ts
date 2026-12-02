import { expect } from '@playwright/test';
import { test, signIn, save, remove, api } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

test('connected/admin', async ({ page, users }) => {
  const name = `Browser ${process.env.CANDIDATE_RUN_ID}`;
  await signIn(page, users.admin, '#/o/Account/new');
  await page.getByLabel('Name', { exact: true }).fill(name);
  await page.locator('input[data-field=Compat_Text__c]').fill('Canonical value');
  await save(page);
  const record = page.url();
  await expect(page.locator('main h1')).toHaveText(name);
  await page.locator('.p-title > a[href$="/edit"]').click();
  await expect(page.locator('input[data-field=Compat_Text__c]')).toHaveValue('Canonical value');
  await page.getByLabel('Name', { exact: true }).fill(name + ' edited');
  await save(page);
  await expect(page.locator('main h1')).toHaveText(name + ' edited');
  await page.reload();
  await expect(page.locator('main h1')).toHaveText(name + ' edited');
  await remove(page);
  await page.goto(record);
  await expect(page.locator('main h1')).toHaveText('Page not found');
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
  await expect(page.locator('main h1')).toHaveText(name);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  if (mutation === 'save') {
    await page.locator('.p-title > a[href$="/edit"]').click();
    await page.getByLabel('Name', { exact: true }).fill(name + ' updated');
    await page.route(`**/sobjects/Account/${id}`, route => route.request().method() === 'GET' ? route.abort('failed') : route.continue());
    await page.locator('form button[type=submit]').click();
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page.locator('main h1')).not.toHaveText(name);
    await page.unroute(`**/sobjects/Account/${id}`);
    await page.getByRole('alert').getByRole('button').click();
    await expect(page.locator('main h1')).toHaveText(name + ' updated');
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
  await expect(page.locator('main h1')).toHaveText('Page not found');
});
test('connected/locales', async ({ page, users }) => {
  await signIn(page, users.admin);
  for (const [code, lang, dir] of [['en_US', 'en-US', 'ltr'], ['fr', 'fr', 'ltr'], ['de', 'de', 'ltr'], ['pt_BR', 'pt-BR', 'ltr'], ['iw', 'he', 'rtl']]) {
    await page.locator('header select').first().selectOption(code);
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
