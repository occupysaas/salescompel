import { expect } from '@playwright/test';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { randomBytes } from 'node:crypto';
import { owner, signIn, test, type Login } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';

// Enabling person accounts can't be undone, so the spec gets its own tenant
// instead of changing the shared one every other spec uses.
function personTenantAdmin(): { admin: Login; token: string } {
  const run = process.env.CANDIDATE_RUN_ID!;
  // A retry gets a new tenant: provisioning the same id twice fails.
  const tenant = '00D' + run.slice(0, 10) + randomBytes(1).toString('hex') + 'LWA';
  const token = randomBytes(32).toString('hex');
  owner(['provision'], {
    SALESCOMPEL_TENANT: tenant, SALESCOMPEL_USER: '005000000000001AAA',
    SALESCOMPEL_ROLE: 'admin', SALESCOMPEL_TOKEN: token,
  });
  owner(['person-accounts', 'enable', '--tenant', tenant]);
  const username = `p78-${run}-${randomBytes(4).toString('hex')}@example.invalid`;
  const password = 'P78!' + randomBytes(24).toString('hex');
  const id = owner(['user', 'create'], {
    SALESCOMPEL_TENANT: tenant, SALESCOMPEL_USERNAME: username, SALESCOMPEL_PASSWORD: password,
    SALESCOMPEL_PROFILE: 'System Administrator',
  });
  const path = join(dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!), 'principals.json');
  const retained = JSON.parse(readFileSync(path, 'utf8'));
  retained.users.push(id);
  writeFileSync(path, JSON.stringify(retained), { mode: 0o600 });
  return { admin: { username, password, id }, token };
}

test('person account: create from the Accounts tab and log a call', async ({ page, request }) => {
  const last = 'Person' + process.env.CANDIDATE_RUN_ID;
  const { admin, token } = personTenantAdmin();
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
