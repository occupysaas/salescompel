import { expect } from '@playwright/test';
import { test, signIn } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { isSearchResponse, isViewedRecordResponse } from './helpers/search-responses';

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
  const searchResponse = page.waitForResponse(response => isSearchResponse(response, name));
  await box.fill(name);
  expect((await searchResponse).ok()).toBe(true);
  const options = page.getByRole('listbox', { name: 'Search records', exact: true }).getByRole('option');
  await expect(options).toHaveCount(2);
  await box.press('ArrowDown');
  await expect(options.nth(0)).toHaveAttribute('aria-selected', 'true');
  await expect(box).toHaveAttribute('aria-activedescendant', 'global-search-option-0');
  await box.press('ArrowDown');
  await expect(options.nth(1)).toHaveAttribute('aria-selected', 'true');
  await box.press('ArrowUp');
  await expect(options.nth(0)).toHaveAttribute('aria-selected', 'true');
  const firstView = page.waitForResponse(response => isViewedRecordResponse(response, ids));
  await box.press('Enter');
  expect((await firstView).ok()).toBe(true);
  await expect(page).toHaveURL(new RegExp(`#/r/Account/(${ids.join('|')})$`));
  // The record opens as a modal; the header search is behind it until it closes.
  const record = page.getByRole('dialog', { name: new RegExp(`^${name} [AB]$`) });
  await expect(record).toBeVisible();
  await record.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(record).toBeHidden();
  // Reopen with no active option; Enter navigates to the full results route.
  const nextSearch = page.waitForResponse(response => isSearchResponse(response, name));
  await box.fill(name);
  expect((await nextSearch).ok()).toBe(true);
  await expect(options).toHaveCount(2);
  await box.press('Enter');
  await expect(page).toHaveURL(url => url.hash === `#/search?q=${encodeURIComponent(name)}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Search results for “${name}”`);
  const viewedB = page.waitForResponse(response => isViewedRecordResponse(response, [ids[1]!]));
  await page.getByRole('main').getByRole('link', { name: `${name} B`, exact: true }).click();
  expect((await viewedB).ok()).toBe(true);
  await expect(page).toHaveURL(new RegExp(`#/r/Account/${ids[1]}$`));
  const recordB = page.getByRole('dialog', { name: `${name} B`, exact: true });
  await expect(recordB).toBeVisible();
  await recordB.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(recordB).toBeHidden();
  // FOR VIEW committed before its response above; auto-wait on the recent
  // options after focusing the empty header box.
  await box.fill('');
  await box.press('Tab');
  await box.focus();
  await expect(page.getByText('Recently viewed', { exact: true })).toBeVisible();
  await expect(options.filter({ hasText: `${name} B` })).toHaveCount(1);
  await expect(options.nth(0)).toContainText(`${name} B`);
});
