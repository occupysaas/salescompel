// The home pages against a made-up organization: what only a browser can show (docs/ui-ux.md, "Home pages and charts").
import { test, expect } from '@playwright/test';
import { homeApi } from './home-mock.ts';

const card = (page: import('@playwright/test').Page, name: string) => page.getByRole('region', { name, exact: true });

test('Mine and All ask again, are shared by Home and Sales, and survive a reload', async ({ page }) => {
  const batches = await homeApi(page);
  await page.goto('/#/');
  const pipeline = card(page, 'Open pipeline'), all = page.getByRole('button', { name: 'All', exact: true });
  await expect(pipeline).toContainText('$1,200,000'); await expect(pipeline).toContainText('Deals: 37');
  await all.click();
  await expect(pipeline).toContainText('$4,650,000'); await expect(all).toHaveAttribute('aria-pressed', 'true');
  expect(batches.at(-1)!.filter(soql => soql.includes("OwnerId = '005000000000001AAA'"))).toHaveLength(1); // the person's own tasks
  await page.goto('/#/sales'); await expect(pipeline).toContainText('$4,650,000');
  await page.reload();
  await expect(pipeline).toContainText('$4,650,000'); await expect(all).toHaveAttribute('aria-pressed', 'true');
});

test('a chart tells its values on focus, on hover and as a table', async ({ page }) => {
  await homeApi(page);
  await page.goto('/#/');
  const chart = page.getByRole('figure', { name: 'Won by month', exact: true }), columns = chart.getByRole('img');
  await expect(columns).toHaveCount(6);
  const tip = chart.locator('.tip:visible');
  await expect(tip).toHaveCount(0);
  await columns.last().focus(); await expect(tip).toContainText('$310,000');
  await columns.nth(4).hover(); await expect(tip.last()).toContainText('$310,000'); await expect(tip.first()).toContainText('$185,000');
  await page.mouse.move(0, 0);
  const toggle = chart.getByRole('button', { name: 'Show as a table', exact: true });
  await toggle.click(); await expect(toggle).toHaveAttribute('aria-pressed', 'true'); await expect(toggle).toBeFocused();
  await expect(chart.getByRole('table', { name: 'Won by month', exact: true }).getByRole('row')).toHaveCount(7);
  await toggle.click(); await expect(columns).toHaveCount(6);
});

test('bars stand on their baseline and are as long as their share', async ({ page }) => {
  await homeApi(page);
  await page.goto('/#/');
  const box = async (selector: string, i: number) => (await page.locator(selector).nth(i).boundingBox())!;
  await expect(page.locator('.plot')).toHaveCount(6);
  const plot = await box('.plot', 5), column = await box('.plot .fill', 5);
  expect(column.width).toBeLessThanOrEqual(24);
  expect(Math.abs(plot.y + plot.height - (column.y + column.height))).toBeLessThan(2);
  const [web, referral] = [await box('.track .fill', 0), await box('.track .fill', 1)];
  const track = await box('.track', 0);
  expect(Math.abs(web.height - track.height)).toBeLessThan(1); expect(Math.abs(web.y - track.y)).toBeLessThan(1);
  expect(Math.abs(referral.width / web.width - 11 / 18)).toBeLessThan(.02);
});

test('Refresh also asks for the items to approve again', async ({ page }) => {
  let asked = 0;
  page.on('request', request => { if (request.url().includes('ProcessInstanceWorkitem')) asked++; });
  await homeApi(page);
  await page.goto('/#/');
  await expect(card(page, 'Open pipeline')).toContainText('Deals: 37'); await expect.poll(() => asked).toBe(1);
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect.poll(() => asked).toBe(2);
});

test('one failed card offers Retry beside the working ones', async ({ page }) => {
  let fail = true;
  const batches = await homeApi(page, { answer: soql => fail && soql.includes('GROUP BY StageName') ? { statusCode: 503, result: [{ errorCode: 'SERVER_UNAVAILABLE', message: 'x' }] } : undefined });
  await page.goto('/#/sales');
  const stages = card(page, 'Open pipeline by stage');
  await expect(stages.getByRole('alert')).toBeVisible(); await expect(page.getByRole('alert')).toHaveCount(1);
  await expect(card(page, 'Won by month').getByRole('figure')).toBeVisible();
  fail = false; const before = batches.length;
  await stages.getByRole('button', { name: 'Try again', exact: true }).click();
  await expect(stages.getByRole('figure')).toBeVisible();
  expect(batches.length).toBe(before + 1); expect(batches.at(-1)).toHaveLength(2);
});

for (const path of ['/', '/sales', '/service', '/marketing', '/settings']) {
  test(`nothing overflows at 360px: ${path}`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await homeApi(page);
    await page.goto(`/#${path}`);
    await expect(page.locator('main h1')).toBeVisible(); await expect(page.locator('main [aria-busy="true"]')).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
    const wide = await page.locator('main .p-panel').evaluateAll(cards => cards.filter(c => c.scrollWidth > c.clientWidth).map(c => c.getAttribute('aria-label')));
    expect(wide).toEqual([]);
  });
}

test('right to left mirrors the charts', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('salescompel.locale', 'iw'));
  await homeApi(page, { language: 'iw' });
  await page.goto('/#/');
  await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
  const columns = page.locator('.plot'); await expect(columns).toHaveCount(6);
  expect((await columns.first().boundingBox())!.x).toBeGreaterThan((await columns.last().boundingBox())!.x);
  const [track, bar] = [(await page.locator('.track').nth(1).boundingBox())!, (await page.locator('.track .fill').nth(1).boundingBox())!];
  expect(Math.abs(track.x + track.width - (bar.x + bar.width))).toBeLessThan(2);
});
