import { expect } from '@playwright/test';
import { test, signIn, api, messagesFor } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { chooseLanguage } from './helpers/header';

// Delete a record, find it in the Recycle Bin, restore it and see it again, in
// every catalog language. Each run empties the bin of what it made.
for (const locale of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
  test(`recycle-bin journey ${locale}`, async ({ page, request, users }) => {
    test.setTimeout(120000);
    const text = messagesFor(locale);
    const name = `p30-bin-${process.env.CANDIDATE_RUN_ID}-${locale}`;
    const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
    try {
      await signIn(page, users.admin);
      await chooseLanguage(page, locale);
      await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');

      // Delete from the record; the confirmation names the 15 days.
      await page.goto(`/#/r/Account/${id}`);
      const record = page.getByRole('dialog', { name, exact: true });
      await expect(record).toBeVisible();
      await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
      await record.locator('[data-action="delete"]').click();
      await expect(page.getByRole('dialog')).toHaveCount(2);
      const confirm = page.getByRole('dialog').last();
      await expect(confirm).toContainText(text['record.deleteRecycleNote']);
      await confirm.getByRole('button').last().click();
      await expect(page.getByRole('dialog')).toHaveCount(0);

      // Recycle Bin is in the Settings menu.
      await page.locator('#app-nav').getByRole('button', { name: text['nav.settings'], exact: true }).click();
      await page.getByRole('link', { name: text['nav.recycleBin'], exact: true }).click();
      await expect(page.locator('main h1')).toHaveText(text['nav.recycleBin']);
      await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
      const row = page.getByRole('checkbox', { name: text['recycleBin.selectRow'].replace('{name}', name), exact: true });
      await expect(row).toBeVisible();
      await row.check();
      await page.getByRole('button', { name: text['recycleBin.restore'], exact: true }).click();
      await expect(row).toHaveCount(0);

      // The record is back and opens again.
      await page.goto(`/#/r/Account/${id}`);
      await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
      await expect(page.getByRole('alert')).toHaveCount(0);
    } finally {
      // Back into the bin and out of it for good, so nothing outlives the run.
      await request.fetch(`${process.env.CANDIDATE_URL}/services/data/v65.0/sobjects/Account/${id}`, {
        method: 'DELETE', headers: { Authorization: `Bearer ${process.env.CANDIDATE_TOKEN}` },
      });
      await api(request, 'candidate/recyclebin/empty', 'POST', { ids: [id] });
    }
  });
}
