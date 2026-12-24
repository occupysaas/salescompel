import { expect } from '@playwright/test';
import { api, messagesFor, save, signIn, test } from './helpers/app-session';
import { removeLeadFixtures, type LeadFixtures } from '../../compat/clients/node/src/candidate-leads-cleanup.ts';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { chooseLanguage } from './helpers/header';

for (const locale of ['en_US', 'iw']) test(`quote journey ${locale}`, async ({ page, request, users }) => {
  const name = `p53-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`;
  const text = messagesFor(locale), cleanup: LeadFixtures = [];
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const amount = (label: string) => page.locator('dl').filter({ has: page.getByText(label, { exact: true }) }).locator('dd');
  const create = async (object: string, data: Record<string, unknown>) => {
    const { id } = await api(request, 'sobjects/' + object, 'POST', data);
    cleanup.push([object, id]);
    return id as string;
  };
  await withReportCleanup(async () => {
    const books = await api(request, 'query?q=' + encodeURIComponent('SELECT Id FROM Pricebook2 WHERE IsStandard = true'));
    const product = async (suffix: string, price: number) => {
      const id = await create('Product2', { Name: name + suffix, IsActive: true });
      const entry = await create('PricebookEntry', { Product2Id: id, Pricebook2Id: books.records[0].Id, UnitPrice: price, IsActive: true });
      return { id, entry };
    };
    const original = await product(' original', 100), extra = await product(' extra', 50);
    const opportunity = await create('Opportunity', { Name: name, StageName: 'Qualify', CloseDate: '2026-12-31', OwnerId: users.admin.id });
    await api(request, 'sobjects/OpportunityLineItem', 'POST', { OpportunityId: opportunity, PricebookEntryId: original.entry, Quantity: 1, UnitPrice: 100 });
    const route = '#/r/Opportunity/' + opportunity;
    await signIn(page, users.admin, route);
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    await page.getByRole('link', { name: text['quote.new'], exact: true }).click();
    await field('Quote Name').fill(name);
    // New Quote opens over the opportunity, and Save returns to it.
    await save(page);
    await expect(page).toHaveURL(new RegExp(`${route}$`));
    const quote = (await api(request, 'query?q=' + encodeURIComponent(`SELECT Id FROM Quote WHERE OpportunityId = '${opportunity}'`))).records[0].Id as string;
    cleanup.push(['Quote', quote]);
    const quoteURL = '/#/r/Quote/' + quote;
    await page.goto(quoteURL);
    await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
    const lines = page.getByRole('table', { name: 'Quote Line Items', exact: true });
    await expect(lines.locator('tbody tr')).toHaveCount(1);
    await expect(lines.locator(`a[href="#/r/Product2/${original.id}"]`)).toBeVisible();
    await expect(amount('Total Price')).toContainText('100.00');
    const panel = page.locator('section.p-panel').filter({ has: page.getByRole('heading', { name: 'Quote Line Items', exact: true }) });
    await panel.getByRole('link', { name: text['action.new'], exact: true }).click();
    await field('Price Book Entry ID').fill(extra.entry);
    await expect(field('Sales Price')).toHaveValue('50');
    await field('Quantity').fill('2');
    await field('Discount').fill('10');
    await save(page);
    await page.goto(quoteURL);
    await expect(lines.locator('tbody tr')).toHaveCount(2);
    await expect(lines.locator(`a[href="#/r/Product2/${extra.id}"]`)).toBeVisible();
    await expect(amount('Subtotal')).toContainText('200.00');
    await expect(amount('Total Price')).toContainText('190.00');
    await expect(amount('Grand Total')).toContainText('190.00');

    const start = { name: text['quote.startSync'], exact: true };
    await page.getByRole('button', start).click();
    const confirmation = page.getByRole('dialog', start);
    await confirmation.getByRole('button', start).click();
    await expect(page.getByRole('button', { name: text['quote.stopSync'], exact: true })).toBeVisible();
    await page.goto('/' + route);
    const products = page.getByRole('table', { name: 'Opportunity Products', exact: true });
    await expect(products.locator('tbody tr')).toHaveCount(2);
    await expect(products.getByRole('row').filter({ hasText: name + ' original' })).toContainText('100.00');
    await expect(products.getByRole('row').filter({ hasText: name + ' extra' })).toContainText('90.00');
    await expect(amount('Amount')).toContainText('190.00');
  }, () => removeLeadFixtures(cleanup, 'browser admin', (object, id) =>
    api(request, `sobjects/${object}/${id}`, 'DELETE')));
});
