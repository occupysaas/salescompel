import { expect } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { test, signIn, api, owner, save } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

function tenant() {
  return JSON.parse(readFileSync(join(dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!), 'principals.json'), 'utf8')).tenants.first;
}
test('field hidden by field-level security never renders', async ({ page, request, users }) => {
  const name = `p36-fls-${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name, Compat_Text__c: 'browser hidden secret' })).json();
  await signIn(page, users.restricted, '#/o/Account');
  for (const path of ['#/o/Account', `#/r/Account/${id}`, `#/r/Account/${id}/edit`, '#/o/Account/new']) {
    await page.goto('/' + path);
    await expect(page.locator('main h1')).toBeVisible();
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    if (path.endsWith('/edit') || path.endsWith('/new')) await expect(page.getByLabel('Name', { exact: true })).toBeVisible();
    else if (path === '#/o/Account') await expect(page.getByRole('columnheader').first()).toBeVisible();
    else await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
    await expect(page.locator('main')).not.toContainText('browser hidden secret');
    await expect(page.locator('[data-field=Compat_Text__c]')).toHaveCount(0);
  }
});
test('hidden record matches unknown id', async ({ page, request, users }) => {
  const name = `p36-private-${process.env.CANDIDATE_RUN_ID}`;
  const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
  const childName = name + '-contact';
  await createBrowserFixture(request, 'Contact', { LastName: childName, AccountId: id });
  owner(['sharing', 'set-default', '--tenant', tenant(), '--object', 'Account', '--access', 'None']);
  try {
    await signIn(page, users.restricted, `#/r/Account/${id}`);
    const missing = page.getByRole('dialog', { name: 'Page not found', exact: true });
    await expect(missing).toBeVisible();
    const hidden = await missing.innerText();
    await page.goto('/#/r/Account/001000000000000AAA');
    await expect(missing).toBeVisible();
    expect(await missing.innerText()).toBe(hidden);
    await expect(page.locator('main')).not.toContainText(name);
    await page.goto('/#/o/Account');
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    await expect(page.getByRole('link', { name, exact: true })).toHaveCount(0);
    await page.goto(`/#/r/Account/${id}/related/Contacts`);
    await expect(page.locator('main h1')).toHaveText('Page not found');
    await expect(page.getByRole('link', { name: childName, exact: true })).toHaveCount(0);
    await page.goto('/#/o/Contact');
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    await expect(page.getByRole('link', { name, exact: true })).toHaveCount(0);
    await expect(page.getByRole('link', { name: childName, exact: true })).toHaveCount(0);
  } finally {
    owner(['sharing', 'set-default', '--tenant', tenant(), '--object', 'Account', '--access', 'Edit']);
  }
});
test('session ends when the user is deactivated', async ({ page, request, users }) => {
  await signIn(page, users.restricted, '#/settings');
  await api(request, `sobjects/User/${users.restricted.id}`, 'PATCH', { IsActive: false });
  try {
    await page.locator('main a[href="#/o/Account"]').click();
    await expect(page).toHaveURL(/#\/signed-out\?.*reason=expired/);
    await expect(page.locator('main').getByRole('status')).toContainText('session');
    await expect(page.locator('table, form')).toHaveCount(0);
  } finally {
    await api(request, `sobjects/User/${users.restricted.id}`, 'PATCH', { IsActive: true });
  }
});
test('custom object works without a stored layout', async ({ page, request, users }) => {
  // The schema acceptance CLI fixture creates Projects without layout set/assign.
  const object = process.env.CANDIDATE_CUSTOM_OBJECT!;
  const layout = await api(request, `sobjects/${object}/describe/layouts`);
  expect(layout.layouts[0].id).toBe('00h000000000000AAA');
  expect(layout.layouts[0].detailLayoutSections.length).toBeGreaterThan(0);
  await signIn(page, users.admin, `#/o/${object}`);
  await expect(page.locator('main h1')).toHaveText('Projects');
  await page.locator('main .p-title > a').click();
  const name = `p36-generated-${process.env.CANDIDATE_RUN_ID}`;
  await page.getByLabel('Name', { exact: true }).fill(name);
  await page.getByLabel('Notes', { exact: true }).fill('Generated layout field');
  await save(page);
  const record = page.url();
  await expect(page.locator('main')).toContainText('Generated layout field');
  await page.goto(`/#/o/${object}`);
  await page.getByRole('link', { name, exact: true }).click();
  await expect(page).toHaveURL(record);
});
