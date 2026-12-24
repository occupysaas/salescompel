import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { api, messagesFor, signIn, test, type Login } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';
import { chooseLanguage } from './helpers/header';

// Plan 72: a person runs the original Visit desk flow from an Account page. The flow has two screens: the first asks
// for a visitor (a required text field with a validation rule) and the hosting Account (a record choice) and creates
// a Contact; the second takes a note and can be paused.
const template = readFileSync(new URL('../../compat/fixtures/plan-72/acceptance/P72_Visit.flow-meta.xml', import.meta.url), 'utf8');
const rule = 'Enter at least three letters.'; // the errorMessage of the validation rule in the flow
const slow = { timeout: 30000 }; // waits for the server's reply: a deadline only a hang reaches

// Deploys over the REST endpoint and waits for a successful result.
async function deploy(request: APIRequestContext, zip: Buffer) {
  const headers = { Authorization: `Bearer ${process.env.CANDIDATE_TOKEN}` };
  const base = `${process.env.CANDIDATE_URL}/services/data/v65.0/metadata/deployRequest`;
  const started = await request.post(base, { headers, multipart: {
    entity_content: { name: 'entity_content', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify({ deployOptions: { singlePackage: true, rollbackOnError: true } })) },
    file: { name: 'package.zip', mimeType: 'application/zip', buffer: zip },
  } });
  expect(started.status()).toBe(201);
  const { id } = await started.json();
  await expect.poll(async () => (await (await request.get(`${base}/${id}?includeDetails=true`, { headers })).json()).deployResult.done, { timeout: 60000 }).toBe(true);
  const { deployResult } = await (await request.get(`${base}/${id}?includeDetails=true`, { headers })).json();
  expect(deployResult.success, JSON.stringify(deployResult.details?.componentFailures)).toBe(true);
}

const contactsOf = async (request: APIRequestContext, account: string) =>
  (await api(request, `query?q=${encodeURIComponent(`SELECT Id, LastName FROM Contact WHERE AccountId = '${account}'`)}`)).records as { Id: string; LastName: string }[];

interface Visit { label: string; account: string; accountName: string; visitor: string }

// Deploys a copy of the flow under its own name and label, makes the Account it runs from, runs the journey, and
// removes the Contacts, the Account and the flow. The flow's runs belong to the browser's user and end with the
// journey; a run left by a failed check goes with the flow (its run is then unavailable) or after a day.
async function withVisit(request: APIRequestContext, tag: string, journey: (visit: Visit & { name: string }) => Promise<void>) {
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const name = `Compat_P72_Web_${tag}_${suffix}`;
  const label = `Visit desk ${tag} ${suffix}`;
  const accountName = `P72 Host ${tag} ${suffix}`;
  let account = '';
  await withReportCleanup(async () => {
    expect(template).toContain('<label>Visit desk</label>');
    const file = template.replace('<label>Visit desk</label>', `<label>${label}</label>`);
    await deploy(request, deployZip({ Flow: [name] }, { [`flows/${name}.flow`]: file }));
    account = (await (await createBrowserFixture(request, 'Account', { Name: accountName })).json()).id;
    await journey({ name, label, account, accountName, visitor: `P72 Arrival ${tag} ${suffix}` });
  }, async () => {
    if (account) {
      for (const row of await contactsOf(request, account)) await api(request, `sobjects/Contact/${row.Id}`, 'DELETE');
      await api(request, `sobjects/Account/${account}`, 'DELETE');
    }
    // An active flow can't be deleted: an empty definition deactivates it first.
    await deploy(request, deployZip({ FlowDefinition: [name] }, { [`flowDefinitions/${name}.flowDefinition`]: wrap('FlowDefinition', '') }));
    await deploy(request, destructiveZip({ Flow: [name], FlowDefinition: [name] }));
  });
}

async function scan(page: Page, label: string) {
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  const results = await new AxeBuilder({ page }).analyze();
  await test.info().attach(`screen-flows-axe-${label}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
  const failures = results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
  expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
}

// Names the controls once for a locale: the page's strings come from the catalog, the flow's own from the flow.
function controls(page: Page, locale: string, visit: Visit) {
  const text = messagesFor(locale);
  const record = page.getByRole('dialog', { name: visit.accountName, exact: true });
  const flow = page.getByRole('dialog', { name: visit.label, exact: true });
  return {
    text, record, flow,
    menu: record.getByRole('button', { name: text['screenFlow.run'], exact: true }),
    link: record.getByRole('link', { name: visit.label, exact: true }),
    visitor: flow.getByRole('textbox', { name: 'Visitor surname', exact: true }),
    host: flow.getByRole('combobox', { name: 'Hosting account', exact: true }),
    note: flow.getByRole('textbox', { name: 'Handoff note', exact: true }),
    next: flow.getByRole('button', { name: text['recordType.next'], exact: true }),
    previous: flow.getByRole('button', { name: text['screenFlow.previous'], exact: true }),
    pause: flow.getByRole('button', { name: text['screenFlow.pause'], exact: true }),
    finish: flow.getByRole('button', { name: text['screenFlow.finish'], exact: true }),
    // The window's X and its footer Close share one accessible name.
    cross: flow.locator('header').getByRole('button', { name: text['action.close'], exact: true }),
    closeFooter: flow.locator('footer').getByRole('button', { name: text['action.close'], exact: true }),
  };
}

// Opens the record and starts the flow from its Run flow menu with the mouse.
async function start(page: Page, c: ReturnType<typeof controls>, visit: Visit, user: Login) {
  await signIn(page, user, `#/r/Account/${visit.account}`);
  await expect(c.record).toBeVisible();
  await c.menu.click();
  await c.link.click();
  await expect(page).toHaveURL(/#\/flow-run\/[^/?]+$/, slow);
  await expect(c.flow).toBeVisible();
}

// First screen, with the mouse: a visitor name and the hosting Account.
async function arrive(c: ReturnType<typeof controls>, visit: Visit, visitor = visit.visitor) {
  await expect(c.visitor).toBeVisible();
  await c.visitor.fill(visitor);
  await c.host.selectOption({ label: visit.accountName });
  await c.next.click();
}

test('screen flow keyboard journey en_US', async ({ page, request, users: all }) => {
  // Three metadata deploys (up to 60 s each) and the journey: a deadline only a hang reaches.
  test.setTimeout(360000);
  await withVisit(request, 'kb', async visit => {
    const c = controls(page, 'en_US', visit);
    await signIn(page, all.admin, `#/r/Account/${visit.account}`);
    await expect(c.record).toBeVisible();
    // Enter opens the menu and again follows its link.
    await c.menu.focus();
    await page.keyboard.press('Enter');
    await expect(c.menu).toHaveAttribute('aria-expanded', 'true');
    // The list may hold other active screen flows, so the focus goes to this run's link directly.
    await c.link.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/#\/flow-run\/[^/?]+$/, slow);
    await expect(c.flow).toBeVisible();
    // The first field has the focus when the screen shows.
    await expect(c.visitor).toBeFocused(slow);
    await expect(c.next).toBeEnabled();
    await scan(page, 'arrival');

    // Too short: the flow's own rule answers when Next is pressed, and the focus returns to the field.
    await page.keyboard.type('Jo');
    await page.keyboard.press('Tab');
    await expect(c.host).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(c.host.locator('option:checked')).toHaveText(visit.accountName);
    await page.keyboard.press('Tab');
    await expect(c.next).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(c.flow.getByText(rule, { exact: true })).toBeVisible(slow);
    await expect(c.visitor).toBeFocused(slow);
    await expect(c.visitor).toHaveAttribute('aria-invalid', 'true');
    expect(await contactsOf(request, visit.account)).toEqual([]);

    await page.keyboard.press('Control+A');
    await page.keyboard.type(visit.visitor);
    await page.keyboard.press('Tab');
    await page.keyboard.press('Tab');
    await expect(c.next).toBeFocused();
    await page.keyboard.press('Enter');

    // Second screen: the note has the focus, then Pause, Previous and Finish follow in the footer.
    await expect(c.note).toBeFocused(slow);
    await expect(c.visitor).toHaveCount(0);
    await scan(page, 'handoff');
    await page.keyboard.type('Meet at the west entrance');
    await page.keyboard.press('Tab');
    await expect(c.pause).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(c.previous).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(c.finish).toBeFocused();
    await page.keyboard.press('Enter');

    // Finish closes the window over the record, which stays.
    await expect(c.flow).toBeHidden(slow);
    await expect(c.record).toBeVisible();
    expect((await contactsOf(request, visit.account)).map(row => row.LastName)).toEqual([visit.visitor]);
  });
});

test('screen flow reload journey en_US', async ({ page, request, users: all }) => {
  test.setTimeout(360000);
  await withVisit(request, 'rl', async visit => {
    const c = controls(page, 'en_US', visit);
    await start(page, c, visit, all.admin);
    await arrive(c, visit);
    await expect(c.note).toBeVisible(slow);
    const address = page.url();
    // A reload opens the same run on its second screen; going back shows what was typed on the first.
    await page.reload();
    await expect(page).toHaveURL(address);
    await expect(c.flow).toBeVisible();
    await expect(c.note).toBeVisible(slow);
    await scan(page, 'reloaded');
    await c.previous.click();
    await expect(c.visitor).toHaveValue(visit.visitor, slow);
    await expect(c.host.locator('option:checked')).toHaveText(visit.accountName);
    // Next runs the creating element again, as in Salesforce: a second Contact.
    await c.next.click();
    await expect(c.note).toBeVisible(slow);
    await c.finish.click();
    await expect(c.flow).toBeHidden(slow);
    expect((await contactsOf(request, visit.account)).map(row => row.LastName)).toEqual([visit.visitor, visit.visitor]);
  });
});

test('screen flow pause and resume journey en_US', async ({ page, request, users: all }) => {
  test.setTimeout(360000);
  await withVisit(request, 'pr', async visit => {
    const c = controls(page, 'en_US', visit);
    const reason = 'Host is on the way';
    const note = 'Meet at the west entrance';
    await start(page, c, visit, all.admin);
    await arrive(c, visit);
    await c.note.fill(note);
    await c.pause.click();
    const ask = page.getByRole('dialog', { name: c.text['screenFlow.pause'], exact: true });
    await expect(ask).toBeVisible();
    await ask.getByLabel(c.text['screenFlow.reason'], { exact: true }).fill(reason);
    await ask.getByRole('button', { name: c.text['screenFlow.pause'], exact: true }).click();
    await expect(c.flow.getByText(c.text['screenFlow.paused'], { exact: true })).toBeVisible(slow);
    await expect(c.flow.getByText('The visit handoff has been saved.', { exact: true })).toBeVisible();
    await scan(page, 'paused');
    await c.closeFooter.click();
    await expect(c.flow).toBeHidden();

    // The run is listed with its reason; Resume opens the same screen with the saved note.
    await expect(page.locator('[aria-busy="true"]')).toHaveCount(0, slow);
    await expect(c.menu).toBeVisible(slow);
    await c.menu.click();
    await c.record.getByRole('link', { name: /^Paused flows \(\d+\)$/ }).click();
    await expect(page).toHaveURL(/#\/paused-flows$/);
    await expect(page.getByRole('heading', { level: 1, name: c.text['screenFlow.pausedList'], exact: true })).toBeVisible();
    const row = page.getByRole('row').filter({ has: page.getByRole('rowheader', { name: visit.label, exact: true }) });
    await expect(row).toHaveCount(1, slow);
    await expect(row.getByRole('cell').first()).toHaveText(reason);
    await scan(page, 'paused-list');
    await row.getByRole('button', { name: c.text['screenFlow.resume'], exact: true }).click();
    await expect(c.flow).toBeVisible(slow);
    await expect(c.note).toHaveValue(note, slow);
    await scan(page, 'resumed');
    await c.finish.click();
    // Finishing returns to the list, and a finished run is no longer on it.
    await expect(c.flow).toBeHidden(slow);
    await expect(page).toHaveURL(/#\/paused-flows$/);
    await expect(row).toHaveCount(0, slow);
    expect((await contactsOf(request, visit.account)).map(r => r.LastName)).toEqual([visit.visitor]);
  });
});

test('screen flow discard journey en_US', async ({ page, request, users: all }) => {
  test.setTimeout(360000);
  await withVisit(request, 'dc', async visit => {
    const c = controls(page, 'en_US', visit);
    const confirm = page.getByRole('dialog', { name: c.text['screenFlow.closeTitle'], exact: true });
    await start(page, c, visit, all.admin);
    await expect(c.visitor).toBeVisible();

    // Before anything is saved: Escape asks, and Keep editing leaves the run as it was.
    await c.visitor.fill('Ja');
    await page.keyboard.press('Escape');
    await expect(confirm).toBeVisible();
    await expect(confirm.getByText(c.text['screenFlow.close.discard'], { exact: true })).toBeVisible();
    await scan(page, 'discard');
    await expect(confirm.getByRole('button', { name: c.text['form.keepEditing'], exact: true })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(confirm).toBeHidden();
    await expect(c.flow).toBeVisible();
    await expect(c.visitor).toHaveValue('Ja');

    // After the first Next a Contact exists: the question says that saved changes stay.
    await arrive(c, visit);
    await expect(c.note).toBeVisible(slow);
    await c.cross.click();
    await expect(confirm).toBeVisible();
    await expect(confirm.getByText(c.text['screenFlow.close.changed'], { exact: true })).toBeVisible();
    await confirm.getByRole('button', { name: c.text['form.discard'], exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(c.flow).toBeHidden(slow);
    await expect(c.record).toBeVisible();
    expect((await contactsOf(request, visit.account)).map(row => row.LastName)).toEqual([visit.visitor]);
    // The discarded run is gone: it is not offered for resuming.
    await page.goto('/#/paused-flows');
    await expect(page.getByRole('heading', { level: 1, name: c.text['screenFlow.pausedList'], exact: true })).toBeVisible();
    await expect(page.locator('[aria-busy="true"]')).toHaveCount(0, slow);
    await expect(page.getByRole('rowheader', { name: visit.label, exact: true })).toHaveCount(0);
  });
});

test('screen flow first screen iw', async ({ page, request, users: all }) => {
  test.setTimeout(360000);
  await withVisit(request, 'iw', async visit => {
    const c = controls(page, 'iw', visit);
    await signIn(page, all.admin, `#/r/Account/${visit.account}`);
    await chooseLanguage(page, 'iw');
    await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
    await expect(c.record).toBeVisible();
    await expect(c.menu).toBeVisible(slow);
    await c.menu.click();
    await c.link.click();
    await expect(c.flow).toBeVisible(slow);
    await expect(c.visitor).toBeFocused(slow);
    await scan(page, 'arrival-iw');
    // The page's buttons are Hebrew; the flow's labels and its rule message are the flow's own text.
    await expect(c.next).toBeVisible();
    await expect(c.cross).toBeVisible();
    await c.visitor.fill('Jo');
    await c.host.selectOption({ label: visit.accountName });
    await c.next.click();
    await expect(c.flow.getByText(rule, { exact: true })).toBeVisible(slow);
    await scan(page, 'rule-iw');
    // Closing asks in Hebrew; discarding returns to the record.
    await c.cross.click();
    const confirm = page.getByRole('dialog', { name: c.text['screenFlow.closeTitle'], exact: true });
    await expect(confirm).toBeVisible();
    await expect(confirm.getByText(c.text['screenFlow.close.discard'], { exact: true })).toBeVisible();
    await confirm.getByRole('button', { name: c.text['form.discard'], exact: true }).click();
    await expect(c.flow).toBeHidden(slow);
    await expect(c.record).toBeVisible();
    expect(await contactsOf(request, visit.account)).toEqual([]);
  });
});
