import { test, expect } from '@playwright/test';
const id = '001000000000001AAA';
test('record sections, related links, dialog focus trap, cancellation, deletion and shared 404', async ({ page }) => {
  let removed = false;
  await page.route('**/candidate/session/token', route => route.fulfill({ json: { accessToken: 'mock', expiresIn: 300, user: { id: 'u', language: 'en_US' } } }));
  await page.route('**/services/data/v65.0/**', async route => {
    const url = decodeURIComponent(route.request().url());
    let json: unknown;
    if (route.request().method() === 'DELETE') { removed = true; await route.fulfill({ status: 204 }); return; }
    if (url.endsWith('/sobjects')) json = { sobjects: [{ name: 'Thing__c', label: 'Thing', labelPlural: 'Things', queryable: true }, { name: 'Child__c', label: 'Child', labelPlural: 'Children', queryable: true }] };
    else if (url.endsWith('/describe/layouts')) json = { layouts: [{ detailLayoutSections: [{ heading: 'Details', useHeading: true, columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }] }] }], relatedLists: [{ name: 'Children', label: 'Children', sobject: 'Child__c', field: 'Parent__c', columns: [{ name: 'Name', label: 'Name' }], sort: [{ column: 'Name', ascending: true }], limitRows: 5 }] }] };
    else if (url.endsWith('/describe')) json = { name: url.includes('/Child__c/') ? 'Child__c' : 'Thing__c', updateable: true, deletable: true, createable: true, fields: [{ name: 'Name', label: 'Name', nameField: true, type: 'string' }, { name: 'Parent__c', type: 'reference' }] };
    else if (url.endsWith('/storedFields')) json = { storedFields: [] };
    else if (url.includes('FROM Organization')) json = { records: [{ DefaultCurrencyIsoCode: 'USD' }] };
    else if (url.includes('/query')) json = { records: [{ Id: '003000000000001AAA', Name: 'Child sample' }] };
    else if (url.endsWith('404000000000000AAA')) { await route.fulfill({ status: 404, json: [{ errorCode: 'NOT_FOUND' }] }); return; }
    else json = { Id: id, Name: 'Example record' };
    await route.fulfill({ json });
  });
  await page.goto(`/#/r/Thing__c/${id}`);
  const record = page.getByRole('dialog', { name: 'Example record', exact: true });
  await expect(record).toBeVisible();
  const heading = record.getByRole('button', { name: 'Details' });
  await heading.click(); await expect(heading).toHaveAttribute('aria-expanded', 'false');
  await heading.click(); await expect(heading).toHaveAttribute('aria-expanded', 'true');
  await expect(record.getByRole('link', { name: 'View all' })).toHaveAttribute('href', `#/r/Thing__c/${id}/related/Children`);
  await expect(record.getByRole('link', { name: 'New record', exact: true })).toHaveAttribute('href', `#/o/Child__c/new?parent=Parent__c:${id}`);
  // A page link closes the record modal.
  await record.getByRole('link', { name: 'View all' }).click();
  await expect(record).toBeHidden();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Children');
  await expect(page.getByRole('link', { name: 'Child sample' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to record' }).click();
  await expect(record).toBeVisible();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Children');
  const remove = record.getByRole('button', { name: 'Delete record', exact: true });
  const confirmation = page.getByRole('dialog', { name: 'Delete record', exact: true });
  await remove.click(); await expect(confirmation).toBeVisible(); await expect(confirmation.getByRole('button', { name: 'Cancel', exact: true })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(confirmation.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
  await page.keyboard.press('Shift+Tab'); await expect(confirmation.getByRole('button', { name: 'Confirm delete' })).toBeFocused();
  await page.keyboard.press('Tab'); await expect(confirmation.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
  await page.keyboard.press('Tab'); await expect(confirmation.getByRole('button', { name: 'Cancel', exact: true })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(confirmation).not.toBeVisible(); await expect(remove).toBeFocused(); expect(removed).toBe(false);
  // Delete closes to the page underneath: here the related list the record was opened from.
  await remove.click(); await confirmation.getByRole('button', { name: 'Confirm delete' }).click(); await expect(page).toHaveURL(new RegExp(`#/r/Thing__c/${id}/related/Children$`)); expect(removed).toBe(true);
  await expect(record).toBeHidden();
  await page.goto('/#/r/Thing__c/404000000000000AAA');
  const missing = page.getByRole('dialog', { name: 'Page not found', exact: true });
  await expect(missing).toBeVisible(); await expect(missing).toContainText('This page is unavailable.');
  await expect(missing).not.toContainText('Example record');
  await page.goto('/#/unknown'); await expect(missing).toBeHidden(); await expect(page.getByRole('heading', { level: 1 })).toHaveText('Page not found');
});

// docs/ui-ux.md, "Loading": each area waiting on a GET shows the shared spinner, a status named
// "Loading…", inside an aria-busy region. The test holds the request itself until it has seen the
// spinner, then releases it: no network emulation, no fixed waits, no time limits.
test('lists, related lists and dashboard components show the spinner until their data arrives', async ({ page }) => {
  const gates = new Map<string, () => void>();
  const held = (name: string) => new Promise<void>(release => gates.set(name, release));
  const release = (name: string) => gates.get(name)!();
  const waits: Record<string, Promise<void> | undefined> = { list: held('list'), more: held('more'), related: held('related'), run: held('run') };
  await page.route('**/candidate/session/token', route => route.fulfill({ json: { accessToken: 'mock', expiresIn: 300, user: { id: 'u', language: 'en_US' } } }));
  await page.route('**/services/data/v65.0/**', async route => {
    const url = decodeURIComponent(route.request().url());
    let json: unknown = { records: [] };
    if (url.endsWith('/sobjects')) json = { sobjects: [{ name: 'Thing__c', label: 'Thing', labelPlural: 'Things', queryable: true }, { name: 'Child__c', label: 'Child', labelPlural: 'Children', queryable: true }] };
    else if (url.includes('/listviews')) { await route.fulfill({ status: 404, json: [{ errorCode: 'NOT_FOUND' }] }); return; }
    else if (url.endsWith('/describe/layouts')) json = { layouts: [{ detailLayoutSections: [{ heading: 'Details', useHeading: true, columns: 1, layoutRows: [{ layoutItems: [{ layoutComponents: [{ type: 'Field', value: 'Name' }] }] }] }], relatedLists: [{ name: 'Children', label: 'Children', sobject: 'Child__c', field: 'Parent__c', columns: [{ name: 'Name', label: 'Name' }], sort: [{ column: 'Name', ascending: true }], limitRows: 5 }] }] };
    else if (url.endsWith('/describe')) json = { name: url.includes('/Child__c/') ? 'Child__c' : 'Thing__c', labelPlural: 'Things', updateable: true, createable: true, fields: [{ name: 'Name', label: 'Name', nameField: true, type: 'string' }, { name: 'Parent__c', type: 'reference' }] };
    else if (url.endsWith('/storedFields')) json = { storedFields: [] };
    else if (url.includes('FROM Organization')) json = { records: [{ DefaultCurrencyIsoCode: 'USD' }] };
    else if (url.includes('FROM Thing__c ORDER BY')) { await waits.list; json = { records: [{ Id: id, Name: 'Example record' }], nextRecordsUrl: '/services/data/v65.0/query/01gNEXT-2000' }; }
    else if (url.includes('/query/01gNEXT')) { await waits.more; json = { records: [{ Id: '001000000000002AAA', Name: 'Second record' }] }; }
    else if (url.includes('FROM Child__c')) { await waits.related; json = { records: [{ Id: '003000000000001AAA', Name: 'Child sample' }] }; }
    else if (url.endsWith('/candidate/dashboards/d1')) json = { id: 'd1', label: 'Pipeline', folder: 'Private', canEdit: false, lastModifiedDate: '2026-12-12T00:00:00Z', developerName: 'Pipeline', components: [{ type: 'Metric', title: 'Open deals', reportId: 'r1', measure: -1 }, { type: 'Metric', title: 'Won deals', reportId: 'r1', measure: -1 }] };
    else if (url.endsWith('/candidate/dashboards/d1/run')) { await waits.run; json = { ranAt: '2026-12-12T00:00:00Z', components: [{ status: 'ok', value: '41', rows: [], more: 0 }, { status: 'ok', value: '42', rows: [], more: 0 }] }; }
    else if (url.includes(`/sobjects/Thing__c/${id}`)) json = { Id: id, Name: 'Example record' };
    await route.fulfill({ json });
  });
  const main = page.getByRole('main');
  // filter({ has }) searches inside each match, so the inner locator must not start from main.
  const status = page.getByRole('status', { name: 'Loading…', exact: true });
  const loading = main.getByRole('status', { name: 'Loading…', exact: true });
  const busy = main.locator('[aria-busy="true"]').filter({ has: status });

  // An object list: the spinner replaces the rows on first load.
  await page.goto('/#/o/Thing__c');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Things');
  await expect(loading).toBeVisible(); await expect(busy).toHaveCount(1);
  await expect(main.getByRole('table')).toHaveCount(0);
  release('list');
  await expect(main.getByRole('link', { name: 'Example record' })).toBeVisible();
  await expect(loading).toHaveCount(0); await expect(main.locator('[aria-busy="true"]')).toHaveCount(0);
  // Load more keeps the rows and puts the spinner where the button was.
  await main.getByRole('button', { name: 'Load more' }).click();
  await expect(loading).toBeVisible(); await expect(busy).toHaveCount(1);
  await expect(main.getByRole('link', { name: 'Example record' })).toBeVisible();
  await expect(main.getByRole('button', { name: 'Load more' })).toHaveCount(0);
  release('more');
  await expect(main.getByRole('link', { name: 'Second record' })).toBeVisible();
  // The focused button became the spinner; focus moves to the first new row, not to the page body.
  await expect(main.getByRole('link', { name: 'Second record' })).toBeFocused();
  await expect(loading).toHaveCount(0);

  // A record: its related list waits with its own spinner while the record body is usable.
  await page.goto(`/#/r/Thing__c/${id}`);
  const record = page.getByRole('dialog', { name: 'Example record', exact: true });
  await expect(record.getByRole('button', { name: 'Details' })).toBeVisible();
  const recordLoading = record.getByRole('status', { name: 'Loading…', exact: true });
  await expect(recordLoading).toHaveCount(1);
  await expect(record.locator('[aria-busy="true"]').filter({ has: status })).toHaveCount(1);
  await expect(record.getByRole('link', { name: 'Child sample' })).toHaveCount(0);
  release('related');
  await expect(record.getByRole('link', { name: 'Child sample' })).toBeVisible();
  await expect(recordLoading).toHaveCount(0); await expect(record.locator('[aria-busy="true"]')).toHaveCount(0);
  await record.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(record).toBeHidden();

  // A dashboard: each component shows its own spinner until the run answers.
  await page.goto('/#/analytics/dashboards/d1');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Pipeline');
  const cards = main.getByRole('article');
  await expect(cards).toHaveCount(2);
  for (const card of await cards.all()) {
    await expect(card).toHaveAttribute('aria-busy', 'true');
    await expect(card.getByRole('status', { name: 'Loading…', exact: true })).toBeVisible();
  }
  release('run');
  await expect(cards.nth(1)).toContainText('42');
  await expect(loading).toHaveCount(0); await expect(main.locator('[aria-busy="true"]')).toHaveCount(0);
});
