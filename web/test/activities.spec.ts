import { expect } from '@playwright/test';
import { api, messagesFor, save, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { chooseLanguage } from './helpers/header';

for (const locale of ['en_US', 'iw']) test(`activity journey ${locale}`, async ({ page, request, users }) => {
  const name = `p40-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`;
  const text = messagesFor(locale);
  const { id } = await api(request, 'sobjects/Account', 'POST', { Name: name, OwnerId: users.admin.id });
  const route = '#/r/Account/' + id;
  // Deleting this account also removes any activity saved before a failed assertion.
  await withReportCleanup(async () => {
    await signIn(page, users.admin, route);
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    for (const [action, group] of [['call', 'history'], ['event', 'open']]) {
      const subject = name + ' ' + action;
      await page.getByRole('button', { name: text['activity.' + action], exact: true }).click();
      const form = page.getByRole('dialog').last();
      await form.getByLabel('Subject', { exact: true }).fill(subject);
      if (action === 'event') {
        const year = new Date().getUTCFullYear() + 1;
        await form.getByLabel('Start Date Time', { exact: true }).fill(year + '-01-15T10:00');
        await form.getByLabel('End Date Time', { exact: true }).fill(year + '-01-15T11:00');
      }
      await save(page);
      await expect(page).toHaveURL(new RegExp(route + '$'));
      const list = page.getByRole('table', { name: text['activity.' + group], exact: true });
      await expect(list.getByRole('link', { name: subject, exact: true })).toBeVisible();
    }
  }, () => api(request, 'sobjects/Account/' + id, 'DELETE'));
});
