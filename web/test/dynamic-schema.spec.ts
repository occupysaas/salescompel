import { expect } from '@playwright/test';
import { test, signIn, save } from './helpers/app-session';

test('connected/dynamic-schema', async ({ page, users }) => {
  const object = process.env.CANDIDATE_CUSTOM_OBJECT!;
  await signIn(page, users.admin, `#/o/${object}`);
  await page.locator('main .p-title > a').click();
  const name = `Schema browser ${process.env.CANDIDATE_RUN_ID}`;
  await page.getByLabel('Name', { exact: true }).fill(name);
  await page.getByLabel('Notes', { exact: true }).fill('Browser custom value');
  await page.getByLabel('Project key', { exact: true }).fill('  UI key  ');
  await expect(page.getByLabel('<img src=x onerror=alert(1)>', { exact: true })).toBeVisible();
  await expect(page.locator('img[src=x]')).toHaveCount(0);
  await save(page);
  await expect(page.locator('main')).toContainText('Browser custom value');
  await page.locator('.p-title > a[href$="/edit"]').click();
  await expect(page.getByLabel('Project key', { exact: true })).toHaveValue('  UI key  ');
  await expect(page.getByLabel('Notes', { exact: true })).toHaveValue('Browser custom value');
});
test('connected/dynamic-isolation', async ({ page, users }) => {
  await signIn(page, users.admin);
  await expect(page.getByRole('link', { name: 'Projects', exact: true }).first()).toBeVisible();
  await page.locator('.p-sidebar-bottom button').click();
  await signIn(page, users.other);
  await expect(page.getByRole('link', { name: 'Projects', exact: true })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Other projects', exact: true }).first()).toBeVisible();
});
test('connected/dynamic-stale-response', async ({ page, users }) => {
  await signIn(page, users.admin);
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/sobjects/*/describe', async route => { await held; await route.continue().catch(() => {}); });
  await page.locator('main a[href="#/o/Account"]').click();
  await page.locator('.p-sidebar-bottom button').click();
  release();
  await expect(page).toHaveURL(/#\/signed-out/);
  await expect(page.locator('table, form')).toHaveCount(0);
});

// Standard User can read the custom object's name, but not its custom fields.
test('connected/dynamic-restricted', async ({ page, users }) => {
  await signIn(page, users.restricted, `#/o/${process.env.CANDIDATE_CUSTOM_OBJECT}`);
  await expect(page.getByRole('columnheader', { name: 'Name', exact: true })).toBeVisible();
  await expect(page.getByRole('columnheader')).toHaveCount(1);
  await expect(page.getByRole('columnheader')).toHaveText(['Name']);
});
