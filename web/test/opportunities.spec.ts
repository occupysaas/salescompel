import AxeBuilder from '@axe-core/playwright';
import { expect } from '@playwright/test';
import { randomBytes } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { test, signIn, save, api, owner, candidateTenant, messagesFor } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

for (const locale of ['en_US', 'iw']) test(`opportunity journey ${locale}`, async ({ page, request, users }) => {
  const name = `p38-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`;
  const { id: account } = await (await createBrowserFixture(request, 'Account', { Name: name + ' account' })).json();
  const { id: contact } = await (await createBrowserFixture(request, 'Contact', { LastName: name + ' contact', AccountId: account })).json();
  await signIn(page, users.admin, '#/o/Opportunity/new');
  await page.locator('.p-preferences select').first().selectOption(locale);
  await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
  const text = messagesFor(locale);
  await page.getByLabel('Opportunity Name', { exact: true }).fill(name);
  await page.getByLabel('Account ID', { exact: true }).fill(account);
  await page.getByLabel('Close Date', { exact: true }).fill('2026-12-31');
  await page.getByLabel('Stage', { exact: true }).selectOption('Qualify');
  await save(page);
  const recordURL = page.url();
  const id = recordURL.split('/').at(-1)!;
  await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
  const path = page.getByRole('region', { name: text['path.label'], exact: true });
  await expect(path.locator('ol button[aria-current=step]')).toHaveText('Qualify');
  for (const stage of ['Meet & Present', 'Propose']) {
    await path.getByRole('button', { name: text['path.markComplete'], exact: true }).click();
    await expect(path.locator('ol button[aria-current=step]')).toHaveText(stage);
    await expect(path).toHaveAttribute('aria-busy', 'false');
  }
  await path.getByRole('button', { name: text['path.closed'], exact: true }).click();
  const dialog = page.getByRole('dialog', { name: text['path.closeTitle'], exact: true });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('radio', { name: `${text['path.closeWon']}: Closed Won`, exact: true }).check();
  await dialog.getByRole('button', { name: text['path.save'], exact: true }).click();
  await expect(dialog).not.toBeVisible();
  await expect(path.locator('ol button[aria-current=step]')).toHaveText('Closed Won');
  // RelatedList uses the object's plural metadata label for its heading/caption.
  const history = page.getByRole('table', { name: 'Opportunity Histories', exact: true });
  await expect(history.locator('tbody tr')).toHaveCount(4);
  for (const stage of ['Qualify', 'Meet & Present', 'Propose', 'Closed Won'])
    await expect(history.getByRole('cell', { name: stage, exact: true })).toHaveCount(1);
  const roles = page.locator('section.p-panel').filter({ has: page.getByRole('heading', { name: 'Opportunity Contact Roles', exact: true }) });
  await roles.getByRole('link', { name: text['action.new'], exact: true }).click();
  await page.getByLabel('Contact ID', { exact: true }).fill(contact);
  await page.getByLabel('Role', { exact: true }).selectOption('Decision Maker');
  await page.getByLabel('Primary', { exact: true }).check();
  // Created from the opportunity, so Save returns to it.
  await save(page);
  await expect(page).toHaveURL(recordURL);
  const role = await api(request, `query?q=${encodeURIComponent(`SELECT Id, IsPrimary, ContactId FROM OpportunityContactRole WHERE OpportunityId = '${id}'`)}`);
  expect(role.records).toHaveLength(1);
  expect(role.records[0].IsPrimary).toBe(true);
  expect(role.records[0].ContactId).toBe(contact);
  await page.goto(recordURL);
  await expect(roles.getByRole('table', { name: 'Opportunity Contact Roles', exact: true }).locator('tbody tr')).toHaveCount(1);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  const axe = await new AxeBuilder({ page }).analyze();
  await test.info().attach(`opportunity-axe-${locale}`, { body: JSON.stringify(axe), contentType: 'application/json' });
  expect(axe.violations).toEqual([]);
});

test('opportunity read-only path', async ({ page, users }) => {
  const tag = `p38-readonly-${process.env.CANDIDATE_RUN_ID}-${randomBytes(4).toString('hex')}`;
  const username = tag + '@example.invalid';
  const password = 'P38!' + randomBytes(24).toString('hex');
  const id = owner(['user', 'create'], {
    SALESCOMPEL_TENANT: candidateTenant(), SALESCOMPEL_USERNAME: username,
    SALESCOMPEL_PASSWORD: password, SALESCOMPEL_PROFILE: 'Read Only', SALESCOMPEL_ROLE: '',
  });
  const principals = join(dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!), 'principals.json');
  const retained = JSON.parse(readFileSync(principals, 'utf8'));
  retained.users.push(id);
  writeFileSync(principals, JSON.stringify(retained), { mode: 0o600 });
  // History.CreatedById requires a real setup User. The harness's provisioned
  // token has a synthetic principal, so create through the admin browser session.
  await signIn(page, users.admin, '#/o/Opportunity/new');
  await page.getByLabel('Opportunity Name', { exact: true }).fill(tag);
  await page.getByLabel('Close Date', { exact: true }).fill('2026-12-31');
  await page.getByLabel('Stage', { exact: true }).selectOption('Qualify');
  await save(page);
  const opportunity = page.url().split('/').at(-1)!;
  // Sign out is behind the record modal: close it first.
  await page.getByRole('dialog', { name: tag, exact: true }).getByRole('button', { name: 'Close', exact: true }).click();
  await page.locator('.p-sidebar-bottom button').click();
  await expect(page).toHaveURL(/#\/signed-out/);
  await signIn(page, { id, username, password }, `#/r/Opportunity/${opportunity}`);
  await page.locator('.p-preferences select').first().selectOption('en_US');
  const path = page.getByRole('region', { name: messagesFor('en_US')['path.label'], exact: true });
  await expect(path).toBeVisible();
  await expect(path.locator('ol button')).toHaveCount(5);
  await expect(path.locator('ol button[aria-disabled=true]')).toHaveCount(5);
  await expect(path.locator('ol button[aria-current=step]')).toHaveText('Qualify');
  await expect(path.locator('[data-path-action]')).toHaveCount(0);
  await expect(path.getByRole('dialog')).toHaveCount(0);
});
