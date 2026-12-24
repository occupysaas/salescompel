import { expect } from '@playwright/test';
import { api, messagesFor, save, signIn, test } from './helpers/app-session';
import { removeLeadFixtures, type LeadFixtures } from '../../compat/clients/node/src/candidate-leads-cleanup.ts';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import type { LeadConvertResult } from '../src/records/lead-convert-state';
import { chooseLanguage } from './helpers/header';

for (const locale of ['en_US', 'iw']) test(`campaign journey ${locale}`, async ({ page, request, users }) => {
  const name = `p41-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`;
  const text = messagesFor(locale);
  const cleanup: LeadFixtures = [];
  const total = (label: string) => page.locator('dl').filter({ has: page.getByText(label, { exact: true }) }).locator('dd');
  await withReportCleanup(async () => {
    await signIn(page, users.admin, '#/o/Campaign');
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    await page.locator('a[href="#/o/Campaign/new"]').click();
    await page.locator('form [data-field=Name]').fill(name);
    await save(page);
    const campaignURL = page.url(), campaign = campaignURL.split('/').at(-1)!;
    cleanup.push(['Campaign', campaign]);
    await expect(total('Number Of Contacts')).toHaveText('0');

    const create = async (object: string, fields: Record<string, string>) => {
      const { id } = await api(request, 'sobjects/' + object, 'POST', { ...fields, OwnerId: users.admin.id });
      cleanup.push([object, id]);
      return id as string;
    };
    const lead = await create('Lead', { Company: name, LastName: name + ' lead' });
    const contact = await create('Contact', { LastName: name + ' contact' });
    for (const [object, id] of [['Lead', lead], ['Contact', contact]]) {
      await page.goto(`/#/r/${object}/${id}`);
      await page.getByRole('button', { name: text['campaign.add'], exact: true }).click();
      const dialog = page.getByRole('dialog', { name: text['campaign.add'], exact: true });
      await dialog.getByLabel(text['campaign.campaign'], { exact: true }).fill(campaign);
      await expect(dialog.getByLabel(text['campaign.status'], { exact: true })).toHaveValue('Sent');
      await dialog.getByRole('button', { name: text['action.save'], exact: true }).click();
      await expect(dialog).toBeHidden();
    }
    await page.goto(campaignURL);
    await expect(total('Number Of Contacts')).toHaveText('1');
    await expect(total('Number Of Responses')).toHaveText('0');
    const member = page.getByRole('row').filter({ has: page.getByRole('cell', { name: name + ' contact', exact: true }) });
    await member.locator('a[href*="/r/CampaignMember/"]').first().click();
    await expect(page).toHaveURL(/#\/r\/CampaignMember\/[A-Za-z0-9]{18}$/);
    const memberId = page.url().split('/').at(-1);
    await page.locator(`a[href="#/r/CampaignMember/${memberId}/edit"]`).click();
    await page.locator('form [data-field=Status]').selectOption('Responded');
    await save(page);

    await page.goto(`/#/r/Lead/${lead}/convert`);
    await expect(page.getByLabel(text['lead.opportunityName'], { exact: true })).toHaveValue(name);
    const converted = page.waitForResponse(r => new URL(r.url()).pathname.endsWith(`/candidate/leads/${lead}/convert`) && r.request().method() === 'POST');
    await page.getByRole('button', { name: text['lead.convert'], exact: true }).click();
    const response = await converted;
    expect(response.status()).toBe(200);
    const result: LeadConvertResult = await response.json();
    for (const [object, id] of [['Account', result.accountId], ['Contact', result.contactId], ['Opportunity', result.opportunityId]] as const)
      if (id) cleanup.push([object, id]);
    expect(result.opportunityId).toBeTruthy();
    const roles = await api(request, 'query?q=' + encodeURIComponent(`SELECT Id FROM OpportunityContactRole WHERE OpportunityId = '${result.opportunityId}'`));
    for (const role of roles.records) cleanup.push(['OpportunityContactRole', role.Id]);

    await page.goto(campaignURL);
    const opportunities = page.getByRole('table', { name: 'Opportunities', exact: true });
    await expect(opportunities.locator(`a[href="#/r/Opportunity/${result.opportunityId}"]`)).toHaveText(name);
    for (const [label, value] of [['Leads', '1'], ['Converted Leads', '1'], ['Contacts', '2'], ['Responses', '1'], ['Opportunities', '1']])
      await expect(total('Number Of ' + label)).toHaveText(value);
  }, () => removeLeadFixtures(cleanup, 'browser admin', (object, id) =>
    api(request, `sobjects/${object}/${id}`, 'DELETE')));
});
