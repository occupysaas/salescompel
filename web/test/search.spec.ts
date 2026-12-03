import { expect } from '@playwright/test';
import { test, signIn } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

test('search keyboard and recent journey', async ({ page, request, users }) => {
  const name = `p42search${process.env.CANDIDATE_RUN_ID}`;
  const ids: string[] = [];
  for (const suffix of ['A', 'B']) {
    const { id } = await (await createBrowserFixture(request, 'Account', { Name: `${name} ${suffix}` })).json();
    ids.push(id);
  }
  await signIn(page, users.admin);
  await page.locator('header select').first().selectOption('en_US');
  const box = page.getByRole('combobox', { name: 'Search records', exact: true });
  await box.fill(name);
  const options = page.getByRole('listbox', { name: 'Search records', exact: true }).getByRole('option');
  await expect(options).toHaveCount(2);
  await box.press('ArrowDown');
  await expect(options.nth(0)).toHaveAttribute('aria-selected', 'true');
  await expect(box).toHaveAttribute('aria-activedescendant', await options.nth(0).getAttribute('id') as string);
  await box.press('ArrowDown');
  await expect(options.nth(1)).toHaveAttribute('aria-selected', 'true');
  await box.press('ArrowUp');
  await expect(options.nth(0)).toHaveAttribute('aria-selected', 'true');
  await box.press('Enter');
  await expect(page).toHaveURL(new RegExp(`#/r/Account/(${ids.join('|')})$`));
  await expect(page.locator('main h1')).toContainText(name);
  // Reopen with no active option; Enter navigates to the full results route.
  await box.fill(name);
  await expect(options).toHaveCount(2);
  await box.press('Enter');
  await expect(page).toHaveURL(new RegExp(`#/search\\?q=${name}$`));
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Search results for “${name}”`);
  await page.getByRole('main').getByRole('link', { name: `${name} B`, exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`#/r/Account/${ids[1]}$`));
  await expect(page.locator('main h1')).toHaveText(`${name} B`);
  // Wait for the actual FOR VIEW read to finish via record rendering, then
  // focus the empty header box: recent state comes from the server.
  await box.fill('');
  await box.press('Tab');
  await box.focus();
  await expect(page.getByText('Recently viewed', { exact: true })).toBeVisible();
  await expect(options.filter({ hasText: `${name} B` })).toHaveCount(1);
  await expect(options.nth(0)).toContainText(`${name} B`);
});
