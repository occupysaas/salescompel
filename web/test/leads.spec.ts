import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Page } from '@playwright/test';
import { test, signIn, save, api, createUser, messagesFor } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

const run = process.env.CANDIDATE_RUN_ID;
const english = messagesFor('en_US');
async function create(request: APIRequestContext, object: string, data: Record<string, string>): Promise<string> {
  return (await (await createBrowserFixture(request, object, data)).json()).id;
}
async function settled(page: Page, heading: string) {
  // The heading changes only with the new page, so an old page can't pass a check that expects nothing.
  await expect(page.locator('main h1')).toHaveText(heading);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
}
function convertControls(page: Page, text = english) {
  const title = page.locator('.p-title').first();
  const dialog = page.getByRole('dialog', { name: text['convert.title'], exact: true });
  return {
    title, dialog,
    opener: title.getByRole('button', { name: text['convert.open'], exact: true }),
    submit: dialog.getByRole('button', { name: text['convert.open'], exact: true }),
    status: dialog.locator('select[data-field=convertedStatus]'),
  };
}

for (const locale of ['en_US', 'iw']) test(`lead journey ${locale}`, async ({ page, users }) => {
  const name = `p37-browser-${locale}-${run}`, company = name + ' company', deal = name + ' deal';
  const text = messagesFor(locale);
  const { title, dialog, opener, submit, status } = convertControls(page, text);
  await signIn(page, users.admin);
  await page.locator('header select').first().selectOption(locale);
  await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
  await page.locator('.p-nav-group').first().click();
  await page.locator('nav a[href="#/o/Lead"]').first().click();
  await page.locator('a[href="#/o/Lead/new"]').click();
  await page.locator('input[data-field=LastName]').fill(name);
  await page.locator('input[data-field=Company]').fill(company);
  await save(page);
  const leadURL = page.url(), lead = leadURL.split('/').at(-1)!;
  const listed = page.locator(`a[href="#/r/Lead/${lead}"]`);
  await page.goto('/#/o/Lead');
  await settled(page, 'Leads');
  await expect(listed).toHaveCount(1);

  // Keyboard: the dialog keeps the focus, Enter in a field converts nothing, and Escape returns the focus.
  await page.goto(leadURL);
  await settled(page, name);
  // The page sets its title right after it has focused its heading for the last time.
  await expect(page).toHaveTitle(`${name} | SalesCompel`);
  await opener.focus();
  await page.keyboard.press('Enter');
  await expect(dialog.getByRole('heading', { name: text['convert.title'], exact: true })).toBeFocused();
  await expect(submit).toBeEnabled();
  await page.keyboard.press('Shift+Tab');
  await expect(submit).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(dialog.getByRole('radio').first()).toBeFocused();
  await page.keyboard.press('Enter');
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(opener).toBeFocused();

  await opener.click();
  await expect(status).toHaveValue('Qualified');
  await expect(submit).toBeEnabled();
  await dialog.locator('input[data-field=opportunityName]').fill(deal);
  await page.keyboard.press('Enter');
  const axe = await new AxeBuilder({ page }).analyze();
  await test.info().attach(`lead-axe-${locale}`, { body: JSON.stringify(axe), contentType: 'application/json' });
  expect(axe.violations).toEqual([]);
  await submit.click();
  await expect(page).toHaveURL(/#\/r\/Account\/[A-Za-z0-9]{18}$/);
  const accountURL = page.url();
  await settled(page, company);
  await expect(page.getByRole('status').filter({ hasText: text['a11y.converted'] })).toHaveCount(1);
  await page.getByRole('table', { name: 'Contacts', exact: true }).getByRole('link', { name, exact: true }).click();
  await settled(page, name);
  await expect(page).toHaveURL(/#\/r\/Contact\/[A-Za-z0-9]{18}$/);
  await page.goto(accountURL);
  await page.getByRole('table', { name: 'Opportunities', exact: true }).getByRole('link', { name: deal, exact: true }).click();
  await settled(page, deal);
  await expect(page.getByRole('table', { name: 'Opportunity Contact Roles', exact: true }).locator('tbody tr')).toHaveCount(1);

  // The converted lead is read-only, names its records and has left the list.
  await page.goto(leadURL);
  await settled(page, name);
  await expect(title.getByRole('link')).toHaveCount(0);
  await expect(title.getByRole('button')).toHaveText([text['action.delete']]);
  for (const object of ['Account', 'Contact', 'Opportunity']) await expect(page.locator(`main dd a[href^="#/r/${object}/"]`)).toHaveCount(1);
  await page.goto('/#/o/Lead');
  await settled(page, 'Leads');
  await expect(listed).toHaveCount(0);
});

test('lead converts into existing records', async ({ page, request, users }) => {
  const name = `p37-existing-${run}`;
  const account = await create(request, 'Account', { Name: name + ' account', Phone: '100' });
  const contact = await create(request, 'Contact', { LastName: name + ' contact', AccountId: account });
  const lead = await create(request, 'Lead', { LastName: name, Company: name + ' company', Phone: '200', Website: 'https://example.invalid' });
  const { dialog, opener, submit, status } = convertControls(page);
  await signIn(page, users.admin, `#/r/Lead/${lead}`);
  await settled(page, name);
  await opener.click();
  await expect(status).toHaveValue('Qualified');
  const existingContact = dialog.getByRole('radio', { name: english['convert.existingContact'], exact: true });
  await expect(existingContact).toBeDisabled();
  await dialog.getByRole('radio', { name: english['convert.existingAccount'], exact: true }).check();
  // A refusal keeps the dialog and its values, and the focus goes to the field.
  const accountId = dialog.getByLabel(english['convert.accountId'], { exact: true });
  await accountId.fill('001000000000000AAA');
  await submit.click();
  await expect(accountId).toHaveAttribute('aria-invalid', 'true');
  await expect(accountId).toBeFocused();
  await expect(accountId).toHaveValue('001000000000000AAA');
  await expect(dialog).toContainText('INVALID_CROSS_REFERENCE_KEY');
  await accountId.fill(account);
  await existingContact.check();
  await expect(dialog.locator(`datalist option[value="${contact}"]`)).toHaveCount(1);
  await dialog.getByLabel(english['convert.contactId'], { exact: true }).fill(contact);
  await dialog.getByRole('checkbox', { name: english['convert.createOpportunity'], exact: true }).uncheck();
  await submit.click();
  await expect(page).toHaveURL(new RegExp(`#/r/Account/${account}$`));
  await settled(page, name + ' account');
  expect(await api(request, `sobjects/Lead/${lead}`)).toMatchObject({ Status: 'Qualified', IsConverted: true, ConvertedAccountId: account, ConvertedContactId: contact, ConvertedOpportunityId: null });
  expect(await api(request, `sobjects/Account/${account}`)).toMatchObject({ Phone: '100', Website: 'https://example.invalid' });
});

test('lead converted elsewhere', async ({ page, request, users }) => {
  const name = `p37-elsewhere-${run}`;
  const account = await create(request, 'Account', { Name: name + ' account' });
  const contact = await create(request, 'Contact', { LastName: name + ' contact', AccountId: account });
  const lead = await create(request, 'Lead', { LastName: name, Company: name + ' company' });
  const { title, dialog, opener, submit, status } = convertControls(page);
  await signIn(page, users.admin, `#/r/Lead/${lead}`);
  await settled(page, name);
  await opener.click();
  await expect(status).toHaveValue('Qualified');
  // Into existing records and without an opportunity, this conversion creates nothing to clean up.
  await api(request, `candidate/leads/${lead}/convert`, 'POST', { convertedStatus: 'Qualified', accountId: account, contactId: contact, doNotCreateOpportunity: true });
  await submit.click();
  await expect(page.getByRole('alert')).toHaveText(english['convert.already']);
  await expect(dialog).toHaveCount(0);
  await expect(page.locator('main h1')).toBeFocused();
  await expect(title.getByRole('link')).toHaveCount(0);
  await expect(title.getByRole('button')).toHaveText([english['action.delete']]);
  await expect(page).toHaveURL(new RegExp(`#/r/Lead/${lead}$`));
});

test('lead read-only view', async ({ page, request }) => {
  const name = `p37-readonly-${run}`;
  const lead = await create(request, 'Lead', { LastName: name, Company: name + ' company' });
  await signIn(page, createUser('Read Only', 'p37-readonly'), `#/r/Lead/${lead}`);
  await settled(page, name);
  const { title } = convertControls(page);
  await expect(title.getByRole('link')).toHaveCount(0);
  await expect(title.getByRole('button')).toHaveCount(0);
  await expect(page.locator('dialog')).toHaveCount(0);
});
