import { expect } from '@playwright/test';
import { signIn, test, tenantAdmin } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';

test('person account: create from the Accounts tab and log a call', async ({ page, request }) => {
  const last = 'Person' + process.env.CANDIDATE_RUN_ID;
  const { admin, token } = tenantAdmin('person');
  await signIn(page, admin, '#/o/Account');
  await page.getByRole('link', { name: 'New record', exact: true }).click();
  const form = page.getByRole('dialog', { name: 'Create record Account' });
  await form.getByRole('radio', { name: 'Person Account' }).check();
  await form.getByRole('button', { name: 'Next' }).click();
  await form.getByLabel('First Name', { exact: true }).fill('Ada');
  await form.getByLabel('Last Name', { exact: true }).fill(last);
  await form.getByLabel(/^(Person )?Email$/).fill('ada@example.org');
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page).toHaveURL(/#\/r\/Account\/\w+$/);
  const id = page.url().split('/').at(-1)!;
  await withReportCleanup(async () => {
    const account = page.getByRole('dialog', { name: 'Ada ' + last });
    await account.getByRole('button', { name: 'Log a Call' }).click();
    const task = page.getByRole('dialog', { name: 'Create record Task' });
    await task.getByLabel('Subject', { exact: true }).fill('Call ' + last);
    await task.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(account.getByRole('link', { name: 'Call ' + last })).toBeVisible();
  }, async () => {
    const response = await request.fetch(`${process.env.CANDIDATE_URL}/services/data/v65.0/sobjects/Account/${id}`, {
      method: 'DELETE', headers: { Authorization: `Bearer ${token}` },
    });
    expect(response.ok(), `DELETE Account ${id}: ${response.status()}`).toBe(true);
  });
});
