import { expect } from '@playwright/test';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { removeLeadFixtures, type LeadFixtures } from '../../compat/clients/node/src/candidate-leads-cleanup.ts';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import type { LeadConvertResult } from '../src/records/lead-convert-state';
import { chooseLanguage } from './helpers/header';

test('lead conversion journey', async ({ page, request, users }) => {
  const company = 'p37-browser-' + process.env.CANDIDATE_RUN_ID;
  const text = messagesFor('en_US');
  const { id } = await api(request, 'sobjects/Lead', 'POST', {
    Company: company, LastName: company + ' contact', OwnerId: users.admin.id,
  });
  const cleanup: LeadFixtures = [['Lead', id]];
  await withReportCleanup(async () => {
    await signIn(page, users.admin, `#/r/Lead/${id}/convert`);
    await chooseLanguage(page, 'en_US');
    const convertDialog = page.getByRole('dialog', { name: text['lead.convert'], exact: true });
    await expect(convertDialog.getByLabel(text['lead.opportunityName'], { exact: true })).toHaveValue(company);
    const converted = page.waitForResponse(r => new URL(r.url()).pathname.endsWith(`/candidate/leads/${id}/convert`) && r.request().method() === 'POST');
    await convertDialog.getByRole('button', { name: text['lead.convert'], exact: true }).click();
    const response = await converted;
    expect(response.status()).toBe(200);
    const result: LeadConvertResult = await response.json();
    for (const [object, target] of [['Account', result.accountId], ['Contact', result.contactId], ['Opportunity', result.opportunityId]] as const)
      if (target) cleanup.push([object, target]);
    expect(result.opportunityId).toBeTruthy();
    const rolesLoaded = page.waitForResponse(r => {
      const query = new URL(r.url()).searchParams.get('q') ?? '';
      return /FROM OpportunityContactRole\b/i.test(query) && query.includes(result.opportunityId!);
    });
    // Converting closes to the Lead dialog underneath, which now shows the converted banner.
    // The Lead dialog is titled by the Lead's name (its LastName here), not by Company.
    await expect(convertDialog).toBeHidden();
    const leadDialog = page.getByRole('dialog', { name: company + ' contact', exact: true });
    await expect(leadDialog).toBeVisible();
    const banner = leadDialog.getByRole('status', { name: text['lead.converted'], exact: true });
    await banner.getByRole('link', { name: text['lead.opportunity'], exact: true }).click();
    const rolesResponse = await rolesLoaded;
    expect(rolesResponse.ok()).toBe(true);
    const { records } = await rolesResponse.json();
    for (const row of records) cleanup.push(['OpportunityContactRole', row.Id]);
    await expect(page).toHaveURL(url => url.hash === `#/r/Opportunity/${result.opportunityId}`);
    // The new Opportunity is named after Company, the convert form's default opportunity name.
    await expect(page.getByRole('dialog', { name: company, exact: true })).toBeVisible();
    const row = page.getByRole('table', { name: 'Opportunity Contact Roles', exact: true }).locator('tbody tr');
    await expect(row).toHaveCount(1);
    // A role has no name column, so its row carries the contact link and an Open link to the role itself.
    await expect(row.getByRole('link')).toHaveCount(2);
    await expect(row.locator(`a[href="#/r/Contact/${result.contactId}"]`)).toHaveCount(1);
    await expect(row.getByRole('link', { name: text['record.open'], exact: true })).toHaveAttribute('href', `#/r/OpportunityContactRole/${records[0].Id}`);
    await expect(row.getByRole('cell', { name: '✓', exact: true })).toBeVisible();
  }, () => removeLeadFixtures(cleanup, 'browser admin', (object, target) =>
    api(request, `sobjects/${object}/${target}`, 'DELETE')));
});
