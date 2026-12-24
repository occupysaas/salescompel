import AxeBuilder from '@axe-core/playwright';
import { expect, type Page } from '@playwright/test';
import { test, signIn, save, api, messagesFor } from './helpers/app-session';
import { chooseLanguage } from './helpers/header';

async function settled(page: Page, heading: string) {
  // The heading changes only with the new page, so an old page can't pass a check that expects nothing.
  await expect(page.locator('main h1')).toHaveText(heading);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
}
// A record opens as a modal titled with its name.
async function settledRecord(page: Page, name: string) {
  await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
}
const field = (page: Page, name: string) => page.locator(`form [data-field=${name}]`);
const related = (page: Page, name: string) => page.locator('section.p-panel').filter({ has: page.getByRole('heading', { name, exact: true }) });
const idOf = (url: string) => url.split('/').at(-1)!;

for (const locale of ['en_US', 'iw']) test(`product journey ${locale}`, async ({ page, request, users }) => {
  const name = `p39-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`, product = name + ' product', book = name + ' book';
  const text = messagesFor(locale);
  const axe = async (label: string) => {
    const result = await new AxeBuilder({ page }).analyze();
    await test.info().attach(`product-axe-${label}-${locale}`, { body: JSON.stringify(result), contentType: 'application/json' });
    expect(result.violations).toEqual([]);
  };
  const addRelated = (list: string) => related(page, list).getByRole('link', { name: text['action.new'], exact: true }).click();
  const standard = (await api(request, `query?q=${encodeURIComponent('SELECT Id FROM Pricebook2 WHERE IsStandard = true')}`)).records[0].Id;

  // Products and price books open from the navigation.
  await signIn(page, users.admin);
  await chooseLanguage(page, locale);
  await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
  await page.locator('#app-nav button[aria-controls=app-nav-menu]').first().click();
  await page.locator('nav a[href="#/o/Pricebook2"]').first().click();
  await settled(page, 'Price Books');
  await expect(page.locator(`a[href="#/r/Pricebook2/${standard}"]`)).toHaveCount(1);
  await page.locator('a[href="#/o/Pricebook2/new"]').click();
  await field(page, 'Name').fill(book);
  await field(page, 'IsActive').check();
  await save(page);
  const bookId = idOf(page.url());
  // The navigation is behind the record modal; a page route closes it.
  await page.goto('/#/o/Product2');
  await settled(page, 'Products');
  await page.locator('a[href="#/o/Product2/new"]').click();
  await field(page, 'Name').fill(product);
  await field(page, 'ProductCode').fill('P39');
  await field(page, 'IsActive').check();
  await save(page);
  const productURL = page.url();

  // The standard price first, then the price in the new price book. Each create returns to the product.
  for (const [pricebook, price] of [[standard, '100'], [bookId, '90']]) {
    await settledRecord(page, product);
    await addRelated('Price Book Entries');
    await expect(field(page, 'Product2Id')).toHaveValue(idOf(productURL));
    await field(page, 'Pricebook2Id').fill(pricebook!);
    await field(page, 'UnitPrice').fill(price!);
    await field(page, 'IsActive').check();
    await save(page);
    await expect(page).toHaveURL(productURL);
  }
  const created = (await api(request, `query?q=${encodeURIComponent(`SELECT Id, Pricebook2Id FROM PricebookEntry WHERE Product2Id = '${idOf(productURL)}'`)}`)).records as { Id: string; Pricebook2Id: string }[];
  const entries = [standard, bookId].map(pricebook => created.find(entry => entry.Pricebook2Id === pricebook)!.Id);
  await settledRecord(page, product);
  const prices = page.getByRole('table', { name: 'Price Book Entries', exact: true });
  await expect(prices.locator('tbody tr')).toHaveCount(2);
  for (const id of entries) await expect(prices.locator(`a[href="#/r/PricebookEntry/${id}"]`)).toHaveText(text['record.open']);

  // The line item form offers only the price book of the opportunity.
  await page.goto('/#/o/Opportunity');
  await settled(page, 'Opportunities');
  await page.locator('a[href="#/o/Opportunity/new"]').click();
  await field(page, 'Name').fill(name);
  await field(page, 'CloseDate').fill('2026-12-31');
  await field(page, 'StageName').selectOption('Qualify');
  await field(page, 'Pricebook2Id').fill(bookId);
  await save(page);
  const opportunityURL = page.url(), opportunity = idOf(page.url());
  await addRelated('Opportunity Products');
  await expect(field(page, 'OpportunityId')).toHaveValue(opportunity);
  await expect(page.getByText(text['lineItem.priceHint'], { exact: true })).toBeVisible();
  await expect(page.locator(`datalist option[value="${entries[1]}"]`)).toHaveCount(1);
  await expect(page.locator(`datalist option[value="${entries[0]}"]`)).toHaveCount(0);
  await field(page, 'PricebookEntryId').fill(entries[1]!);
  await expect(field(page, 'UnitPrice')).toHaveValue('90');
  await field(page, 'Quantity').fill('2');
  await field(page, 'Discount').fill('10');
  await axe('line-form');
  await save(page);
  await expect(page).toHaveURL(opportunityURL);
  const line = (await api(request, `query?q=${encodeURIComponent(`SELECT Id FROM OpportunityLineItem WHERE OpportunityId = '${opportunity}'`)}`)).records[0].Id as string;
  await settledRecord(page, name);
  const lines = page.getByRole('table', { name: 'Opportunity Products', exact: true });
  await expect(lines.locator('tbody tr')).toHaveCount(1);
  await expect(lines.getByRole('cell', { name: /162\.00/ })).toHaveCount(1);
  await expect(page.locator('main dd').filter({ hasText: '162.00' })).toHaveCount(1);
  expect(await api(request, `sobjects/Opportunity/${opportunity}`)).toMatchObject({ Amount: 162, HasOpportunityLineItem: true });
  await axe('opportunity');

  // A new quantity keeps the sales price that the form shows. Amount follows and can't be edited.
  await page.goto(`/#/r/OpportunityLineItem/${line}/edit`);
  await expect(field(page, 'Quantity')).toHaveValue('2');
  await field(page, 'Quantity').fill('3');
  await save(page);
  expect(await api(request, `sobjects/OpportunityLineItem/${line}`)).toMatchObject({ UnitPrice: 90, TotalPrice: 243 });
  await page.goto(opportunityURL + '/edit');
  await expect(page.locator('form output[data-field=Amount]')).toContainText('243.00');
  await expect(page.locator('form input[data-field=Amount]')).toHaveCount(0);
});
