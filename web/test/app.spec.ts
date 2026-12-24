import AxeBuilder from '@axe-core/playwright';
import { expect } from '@playwright/test';
import { test, signIn, save, remove, screenshots, messagesFor } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { chooseLanguage, chooseTheme, expectLanguage, signOut } from './helpers/header';

for (const locale of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
  test(`application journey ${locale}`, async ({ page, request, users }) => {
    test.setTimeout(120000);
    const name = `p36-${process.env.CANDIDATE_RUN_ID}-${locale}`;
    const { id } = await (await createBrowserFixture(request, 'Account', { Name: name })).json();
    // More than one page, real REST writes and real query cursors.
    if (locale === 'en_US') for (let n = 0; n < 51; n++)
      await createBrowserFixture(request, 'Account', { Name: `${name}-page-${String(n).padStart(2, '0')}` });
    await signIn(page, users.admin);
    await chooseLanguage(page, locale);
    await expectLanguage(page, locale);
    await expect.poll(() => page.evaluate(() => localStorage.getItem('salescompel.locale'))).toBe(locale);
    await page.reload();
    await expect(page.locator('nav')).toBeVisible();
    await expectLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    if (locale === 'iw') {
      const nav = await page.locator('nav').boundingBox();
      const main = await page.locator('main').boundingBox();
      expect(nav!.x).toBeGreaterThan(main!.x + main!.width / 2);
    }
    await screenshots(page, `home-${locale}`);
    await page.locator("#app-nav button[aria-controls=app-nav-menu]").first().click();
    // Every entry opens something: nothing in the sidebar is disabled.
    await expect(page.locator('nav button[disabled]')).toHaveCount(0);
    await expect(page.locator('nav a[href="#/"]')).toHaveAttribute('aria-current', 'page');
    const products = page.locator('#app-nav-menu').locator('a[href="#/o/Product2"]');
    await expect(products).toBeVisible();
    await expect(products).toContainText(messagesFor(locale)['preview.nav.products']);
    const leads = page.locator('#app-nav-menu').locator('a[href="#/o/Lead"]');
    await expect(leads).toBeVisible();
    await expect(leads).toContainText(messagesFor(locale)['preview.nav.leads']);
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
    const target = page.locator(`a[href="#/r/Account/${id}"]`);
    for (let pageNumber = 0; pageNumber < 20; pageNumber++) {
      await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
      if (await target.count()) break;
      const more = page.locator('main section > button');
      if (!(await more.count())) break;
      await more.click();
    }
    await expect(target, `Account ${id} was not found within 20 list pages`).toHaveCount(1);
    await target.click();
    const account = page.getByRole('dialog', { name, exact: true });
    const contacts = account.locator('section.p-panel').filter({ has: page.getByRole('heading', { name: 'Contacts', exact: true }) });
    await expect(contacts).toBeVisible();
    await screenshots(page, `record-${locale}`);
    await contacts.locator('a[href*="/related/"]').click();
    await screenshots(page, `related-${locale}`);
    await page.goto(`/#/r/Account/${id}`);
    await contacts.locator('a[href*="/new?parent="]').click();
    await expect(page.locator('input[data-field=AccountId]')).toHaveValue(id);
    await page.locator('input[data-field=LastName]').fill(name);
    await screenshots(page, `form-${locale}`);
    // Created from the account, so Save returns to it; its related list now shows the contact.
    await save(page);
    await expect(page).toHaveURL(new RegExp(`#/r/Account/${id}$`));
    await contacts.getByRole('link', { name, exact: true }).click();
    await expect(page).toHaveURL(/#\/r\/Contact\/[A-Za-z0-9]{18}$/);
    await page.getByRole('dialog', { name, exact: true }).locator('a[href^="#/r/Contact/"][href$="/edit"]').click();
    await page.locator('input[data-field=LastName]').fill(name + ' edited');
    await screenshots(page, `edit-${locale}`);
    await save(page);
    await expect(page.getByRole('dialog', { name: name + ' edited', exact: true })).toBeVisible();
    await remove(page);
    await expect(page.getByRole('link', { name: name + ' edited', exact: true })).toHaveCount(0);
    await page.goto('/#/r/Account/001000000000000AAA');
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    await screenshots(page, `not-found-${locale}`);
    // Sign out is behind the modal; a page route closes it.
    await page.goto('/#/');
    await signOut(page);
    await expect(page).toHaveURL(/#\/signed-out/);
    await page.goto('/#/');
    await expect(page).toHaveURL(/#\/signed-out/);
    await screenshots(page, `signed-out-${locale}`);
  });
}

test('the sidebar can be hidden and shown, and the choice survives a reload', async ({ page, users }) => {
  await signIn(page, users.admin);
  const hide = page.getByRole('button', { name: 'Hide navigation' });
  // It sits right of Home, as tall and a quarter as wide.
  const home = (await page.locator('#app-nav').getByRole('link', { name: 'Home', exact: true }).boundingBox())!;
  const box = (await hide.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(home.x + home.width);
  expect(box.y).toBe(home.y);
  expect(box.height).toBe(home.height);
  expect(Math.abs(box.width - home.width / 4)).toBeLessThan(3);
  await hide.click();
  await expect(page.locator('#app-nav')).toBeHidden();
  const show = page.getByRole('button', { name: 'Show navigation' });
  await expect(show).toBeFocused();
  await page.reload();
  await expect(page.locator('#app-nav')).toBeHidden();
  await page.getByRole('button', { name: 'Show navigation' }).click();
  await expect(page.locator('#app-nav')).toBeVisible();
  await expect(hide).toBeFocused();
});

test('a tile shows its menu, and a page selects its area, which a reload keeps', async ({ page, users }) => {
  await signIn(page, users.admin);
  const nav = page.locator('#app-nav');
  const tile = (name: string) => nav.getByRole('button', { name, exact: true });
  const menu = (name: string) => nav.getByRole('list', { name: `${name} navigation`, exact: true });
  await expect(nav.getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('aria-current', 'page');
  for (const name of ['Sales', 'Service', 'Marketing', 'Settings']) await expect(tile(name)).toHaveAttribute('aria-expanded', 'false');
  // Pressing a tile leaves the page alone.
  await tile('Service').click();
  await expect(tile('Service')).toHaveAttribute('aria-expanded', 'true');
  await expect(tile('Service')).toHaveCSS('background-color', 'rgb(227, 245, 233)');
  await expect(page).toHaveURL(/#\/$/);
  await menu('Service').getByRole('link', { name: 'Contacts', exact: true }).click();
  await expect(page).toHaveURL(/#\/o\/Contact$/);
  await expect(tile('Service')).toHaveAttribute('aria-expanded', 'true');
  await expect(menu('Service').getByRole('link', { name: 'Contacts', exact: true })).toHaveAttribute('aria-current', 'page');
  await page.reload();
  await expect(tile('Service')).toHaveAttribute('aria-expanded', 'true');
  // A page of one other area selects that area.
  await page.goto('/#/forecasts');
  await expect(tile('Sales')).toHaveAttribute('aria-expanded', 'true');
  await tile('Settings').click();
  await expect(menu('Settings').getByRole('list', { name: 'Commerce', exact: true }).getByRole('link')).toHaveText(['Products', 'Price Books']);
  await menu('Settings').getByRole('link', { name: 'Flows', exact: true }).click();
  await expect(page).toHaveURL(/#\/setup\/flows$/);
  await nav.getByRole('link', { name: 'Home', exact: true }).click();
  await expect(page).toHaveURL(/#\/$/);
  await expect(tile('Settings')).toHaveAttribute('aria-expanded', 'false');
});

test('the drawer button opens the navigation at 600px', async ({ page, users }) => {
  await page.setViewportSize({ width: 600, height: 844 });
  await signIn(page, users.admin);
  await expect(page.locator('#app-nav')).toBeHidden();
  await page.locator('button.p-menu').click();
  await expect(page.locator('#app-nav')).toBeVisible();
});

test('application starts light when the browser prefers dark', async ({ page, users }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await signIn(page, users.admin);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.locator('.preview-app')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await chooseTheme(page, 'dark');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.locator('.preview-app')).toHaveCSS('background-color', 'rgb(18, 18, 18)');
});

test('the header names the area, and its menus work by pointer and keyboard', async ({ page, users }) => {
  await signIn(page, users.admin);
  const header = page.locator('.p-header');
  await expect(header.locator('.p-area')).toHaveText('Home');
  await page.locator('#app-nav').getByRole('button', { name: 'Service', exact: true }).click();
  await expect(header.locator('.p-area')).toHaveText('Service');
  await expect(header.getByRole('link', { name: 'Docs', exact: true })).toHaveAttribute('href', /\/docs$/);
  const user = header.getByRole('button', { name: /^User menu/ });
  await user.click();
  await expect(header.getByText(users.admin.username, { exact: true })).toBeVisible();
  await expect(header.getByRole('menuitemradio', { name: 'Light', exact: true })).toBeFocused();
  const results = await new AxeBuilder({ page }).include('.p-header').analyze();
  expect(results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical')).toEqual([]);
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(user).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await expect(header.getByRole('menuitem', { name: 'Sign out', exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(header.getByRole('menu')).toHaveCount(0);
  await expect(user).toBeFocused();
  // A press elsewhere closes a menu.
  await header.getByRole('button', { name: 'Language', exact: true }).click();
  await expect(header.getByRole('menuitemradio', { name: 'English', exact: true })).toBeFocused();
  await page.locator('main h1').click();
  await expect(header.getByRole('menu')).toHaveCount(0);
  await header.getByRole('button', { name: 'Language', exact: true }).click();
  await header.getByRole('menuitemradio', { name: 'Deutsch', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'de');
});

for (const locale of ['en_US', 'iw']) {
  test(`application narrow navigation ${locale}`, async ({ page, users }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await signIn(page, users.admin);
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    const menu = page.locator('button.p-menu');
    const drawer = page.locator('#app-nav');
    await expect(drawer).toBeHidden();
    await menu.focus();
    await page.keyboard.press('Enter');
    await expect(menu).toHaveAttribute('aria-expanded', 'true');
    await expect(drawer).toBeVisible();
    // Reach the Sales tile and a real destination using Tab, without focus injection.
    await page.keyboard.press('Tab');
    await expect(page.locator('nav a[href="#/"]')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.locator('#app-nav button[aria-controls=app-nav-menu]').first()).toBeFocused();
    await page.keyboard.press("Enter");
    const accounts = page.locator('nav a[href="#/o/Account"]').first();
    for (let tabs = 0; tabs < 12; tabs++) {
      if (await accounts.evaluate(element => element === document.activeElement)) break;
      await page.keyboard.press('Tab');
    }
    await expect(accounts, 'Accounts must be reachable within 12 Tab presses').toBeFocused();
    if (locale === 'iw') {
      const bounds = await drawer.boundingBox();
      expect(Math.abs(bounds!.x + bounds!.width - 390)).toBeLessThanOrEqual(1);
      const textLeft = await accounts.evaluate(element => {
        const range = document.createRange(); range.selectNodeContents(element);
        return range.getBoundingClientRect().x;
      });
      expect(textLeft, 'RTL drawer item text must be on the right').toBeGreaterThan(195);
    }
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/#\/o\/Account$/);
    await expect(drawer).toBeHidden();
    await expect(page.getByRole('columnheader').first()).toBeVisible();
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    // Pointer opens/closes the drawer; Escape closes it and returns focus.
    await menu.click(); await expect(drawer).toBeVisible();
    await menu.click(); await expect(drawer).toBeHidden();
    await menu.click(); await expect(drawer).toBeVisible();
    for (const theme of ['light', 'dark']) {
      await chooseTheme(page, theme);
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await menu.hover();
      const results = await new AxeBuilder({ page }).analyze();
      await test.info().attach(`narrow-axe-${theme}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
      expect(results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical')).toEqual([]);
      await page.screenshot({ path: test.info().outputPath(`narrow-navigation-${locale}-${theme}.png`), fullPage: true });
    }
    await page.keyboard.press('Escape');
    await expect(drawer).toBeHidden(); await expect(menu).toBeFocused();
    await menu.click();
    await page.locator('nav a[href="#/o/Contact"]').first().click();
    await expect(page).toHaveURL(/#\/o\/Contact$/);
    await expect(drawer).toBeHidden();
  });

  test(`application long text ${locale}`, async ({ page, request, users }) => {
    test.setTimeout(90000);
    const name = `p36-long-${process.env.CANDIDATE_RUN_ID}-${locale}-${'X'.repeat(240)}`.slice(0, 250);
    const description = 'Long'.repeat(1000);
    const { id } = await (await createBrowserFixture(request, 'Account', { Name: name, Description: description }, [name])).json();
    await signIn(page, users.admin);
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 844 });
      for (const kind of ['list', 'record', 'form']) {
        const path = kind === 'list' ? '/o/Account' : `/r/Account/${id}${kind === 'form' ? '/edit' : ''}`;
        await page.goto(`/#${path}`);
        if (kind === 'list') {
          await expect(page.getByRole('columnheader').first()).toBeVisible();
          const target = page.locator(`a[href="#/r/Account/${id}"]`);
          for (let pageNumber = 0; pageNumber < 20; pageNumber++) {
            await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
            if (await target.count()) break;
            const more = page.locator('main section > button');
            if (!(await more.count())) break;
            await more.click();
          }
          await expect(target, 'Long-text record must appear within 20 list pages').toHaveText(name);
        } else if (kind === 'record') {
          await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
          await expect(page.locator('main dd').filter({ hasText: description })).toHaveCount(1);
        } else {
          await expect(page.locator('input[data-field=Name]')).toHaveValue(name);
          await expect(page.locator('textarea[data-field=Description]')).toHaveValue(description);
        }
        await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
        await expect.poll(() => page.evaluate(() => {
          const root = document.scrollingElement!;
          return root.scrollWidth - root.clientWidth;
        }), { message: `${kind} page must not overflow at ${width}px (${locale})` }).toBeLessThanOrEqual(1);
        await page.screenshot({ path: test.info().outputPath(`long-${kind}-${width}-${locale}.png`), fullPage: true });
      }
    }
  });
}

for (const theme of ['light', 'dark']) {
  test(`application Save hover contrast ${theme}`, async ({ page, users }) => {
    await signIn(page, users.admin, '#/o/Account/new');
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    await chooseTheme(page, theme);
    const save = page.getByRole('dialog').last().locator('footer button[type=submit]');
    await expect(save).toHaveClass(/p-primary/);
    await save.hover();
    const ratio = await save.evaluate(element => {
      const style = getComputedStyle(element);
      const luminance = (color: string) => {
        const channels = color.match(/[\d.]+/g)!.slice(0, 3).map(Number).map(c => {
          const s = c / 255; return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
        });
        return channels[0]! * 0.2126 + channels[1]! * 0.7152 + channels[2]! * 0.0722;
      };
      const a = luminance(style.color), b = luminance(style.backgroundColor);
      return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    });
    expect(ratio, `hovered Save contrast in ${theme}`).toBeGreaterThanOrEqual(4.5);
  });
}

test('application works with blocked storage', async ({ browser, users }) => {
  const context = await browser.newContext({ locale: 'en-US', colorScheme: 'dark', ignoreHTTPSErrors: true, baseURL: process.env.CANDIDATE_URL });
  try {
    await context.addInitScript(() => {
      for (const method of ['getItem', 'setItem']) Object.defineProperty(Storage.prototype, method, {
        configurable: true, value() { throw new DOMException('Storage blocked', 'SecurityError'); },
      });
    });
    const page = await context.newPage();
    const errors: string[] = []; page.on('pageerror', error => errors.push(error.message));
    await page.goto('/#/');
    await expect(page).toHaveURL(/#\/signed-out/);
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await page.getByLabel('Username', { exact: true }).fill(users.admin.username);
    await page.getByLabel('Password', { exact: true }).fill(users.admin.password);
    await page.getByRole('button', { name: 'Allow', exact: true }).click();
    await expect(page.locator('nav')).toBeVisible();
    await expectLanguage(page, 'en_US');
    await chooseTheme(page, 'dark');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await chooseLanguage(page, 'iw');
    await expect(page.locator('html')).toHaveAttribute('lang', 'he');
    await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
    await page.locator('#app-nav button[aria-controls=app-nav-menu]').first().click();
    await page.locator('nav a[href="#/o/Account"]').first().click();
    await expect(page).toHaveURL(/#\/o\/Account$/);
    await expect(page.locator('main h1')).toBeVisible();
    await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await expectLanguage(page, 'iw');
    expect(errors).toEqual([]);
  } finally { await context.close(); }
});
