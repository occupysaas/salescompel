import { expect } from '@playwright/test';
import { test, signIn, save, remove, screenshots } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';

for (const locale of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
  test(`application journey ${locale}`, async ({ page, request, users }) => {
    test.setTimeout(120000);
    const name = `p36-${process.env.CANDIDATE_RUN_ID}-${locale}`;
    const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
    // More than one page, real REST writes and real query cursors.
    if (locale === 'en_US') for (let n = 0; n < 51; n++)
      await createBrowserFixture(request, 'Account', { Name: `${name}-page-${String(n).padStart(2, '0')}` });
    await signIn(page, users.admin);
    await page.locator('header select').first().selectOption(locale);
    await expect(page.locator('header select').first()).toHaveValue(locale);
    await expect.poll(() => page.evaluate(() => localStorage.getItem('salescompel.locale'))).toBe(locale);
    await page.reload();
    await expect(page.locator('nav')).toBeVisible();
    await expect(page.locator('header select').first()).toHaveValue(locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    if (locale === 'iw') {
      const nav = await page.locator('nav').boundingBox();
      const main = await page.locator('main').boundingBox();
      expect(nav!.x).toBeGreaterThan(main!.x + main!.width / 2);
    }
    await screenshots(page, `home-${locale}`);
    await page.locator('.p-nav-group').first().click();
    // The first Sales destination is Leads in every catalog.
    const leads = page.locator('nav ul.p-nav-children').first().locator('button.p-nav-planned').first();
    await expect(leads).toBeDisabled();
    await expect(leads).toHaveAttribute('aria-disabled', 'true');
    await expect(leads.locator('.p-planned-tag')).toBeVisible();
    await page.locator('nav a[href="#/o/Account"]').first().click();
    const header = page.getByRole('columnheader').first();
    await expect(header).toHaveAttribute('aria-sort', 'ascending');
    await header.getByRole('button').click();
    await expect(header).toHaveAttribute('aria-sort', 'descending');
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    const before = await page.locator('tbody tr').count();
    await page.locator('main section > button').click();
    await expect.poll(() => page.locator('tbody tr').count()).toBeGreaterThan(before);
    await screenshots(page, `list-${locale}`);
    // Follow the actual name cell after paging back to ascending order.
    await header.getByRole('button').click();
    while (!(await page.locator(`a[href="#/r/Account/${id}"]`).count()))
      await page.locator('main section > button').click();
    await page.locator(`a[href="#/r/Account/${id}"]`).click();
    const contacts = page.locator('section.p-panel').filter({ has: page.getByRole('heading', { name: 'Contacts', exact: true }) });
    await expect(contacts).toBeVisible();
    await screenshots(page, `record-${locale}`);
    await contacts.locator('a[href*="/related/"]').click();
    await screenshots(page, `related-${locale}`);
    await page.goto(`/#/r/Account/${id}`);
    await contacts.locator('a[href*="/new?parent="]').click();
    await expect(page.locator('input[data-field=AccountId]')).toHaveValue(id);
    await page.locator('input[data-field=LastName]').fill(name);
    await screenshots(page, `form-${locale}`);
    await save(page);
    await page.locator('.p-title > a[href$="/edit"]').click();
    await page.locator('input[data-field=LastName]').fill(name + ' edited');
    await screenshots(page, `edit-${locale}`);
    await save(page);
    await expect(page.locator('main h1')).toContainText(name + ' edited');
    await remove(page);
    await expect(page.getByRole('link', { name: name + ' edited', exact: true })).toHaveCount(0);
    await page.goto('/#/r/Account/001000000000000AAA');
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    await screenshots(page, `not-found-${locale}`);
    await page.locator('.p-sidebar-bottom button').click();
    await expect(page).toHaveURL(/#\/signed-out/);
    await page.goto('/#/');
    await expect(page).toHaveURL(/#\/signed-out/);
    await screenshots(page, `signed-out-${locale}`);
  });
}
