import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Locator } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { chooseLanguage } from './helpers/header';
import { FIELDS, WORKFLOW_PATH, messageFile, messageRun, readWsdl, startListener, waitFor } from '../../compat/clients/node/src/candidate-outbound-message-support.ts';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 98: Setup → Outbound messages. A deploy brings a workflow rule whose message goes to a listener of this file,
// which refuses it. The admin sees the waiting delivery, turns the message off, retries the delivery, turns the message
// on again after the question, reads the detail with its WSDL and deletes the delivery. A delivery counts as failed
// only 24 hours after it was queued, so the Failed view is only seen empty here; the unit tests cover the rest.
// The listener holds every request until the message is off again, so the worker's own next attempt doesn't come in
// between and nothing here waits for a due time. Only a stall would show: the worker gives up on a request after a
// minute, and an expect on the page after Playwright's five seconds.
// The endpoint and the username are compared as booleans and left out of the attached axe results; of the requests a
// failure shows only the number.
test.describe.configure({ mode: 'serial' });

// The address that SALESCOMPEL_CALLOUT_ALLOW opens (CALLOUT_LISTENER_HOST in candidate-acceptance-service.ts).
const LISTENER_HOST = '127.0.0.1';

interface Delivery { id: string; messageId: string; state: string; attempts: number; dueAt: string; updatedAt: string }

// Deploys over the REST endpoint and waits for the result (as workflow-rules.spec.ts does). A refusal shows its codes.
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
  const failures = [deployResult.details?.componentFailures ?? []].flat() as { problem?: string }[];
  expect(deployResult.success, 'deploy: ' + failures.map(f => /\(([a-z-]+)\)$/.exec(f.problem ?? '')?.[1] ?? 'refused')).toBe(true);
}
const workflowZip = (text: string) => deployZip({ Workflow: ['Opportunity'] }, { [WORKFLOW_PATH]: text });

// The place shows exactly this text, which a failure doesn't print.
const holds = (place: Locator, value: string, what: string) =>
  expect.poll(async () => (await place.textContent())?.trim() === value, { message: what }).toBe(true);

for (const locale of ['en_US', 'iw']) test(`outbound messages journey ${locale}`, async ({ page, request, users }) => {
  // Three metadata deploys (up to 60 s each), two attempts of the worker and the page journey: a deadline only a hang reaches.
  test.setTimeout(480_000);
  const text = messagesFor(locale);
  const run = messageRun(process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12), 'Web' + locale.replace(/[^A-Za-z]/g, ''));
  const name = `Opportunity.${run.message}`;
  const user = users.admin.username;
  const listener = await startListener(LISTENER_HOST);
  const endpoint = listener.url + run.path;
  let record = '';
  const scan = async (label: string) => {
    await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
    // The HTML of a finding could hold the endpoint or the username, so only its place is kept.
    const results = (await new AxeBuilder({ page }).analyze()).violations.map(v => ({ id: v.id, impact: v.impact, targets: v.nodes.map(n => n.target) }));
    await test.info().attach(`outbound-messages-axe-${label}-${locale}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
    const failures = results.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  };
  await withReportCleanup(async () => {
    await deploy(request, workflowZip(messageFile(run, endpoint, user)));
    const listed = (await api(request, 'candidate/outboundMessages')).items as { id: string; name: string }[];
    const id = listed.find(m => m.name === run.message)!.id;
    const waiting = async () => ((await api(request, 'candidate/outboundDeliveries?state=waiting')).items as Delivery[]).filter(d => d.messageId === id);
    const failedAttempt = (attempts: number) => waitFor(`attempt ${attempts} of the delivery`, async () => (await waiting()).find(d => d.state === 'pending' && d.attempts === attempts));
    // The endpoint refuses the request that it holds. The message has to be off before.
    const refuse = async (attempts: number) => { listener.release({ status: 500, body: '' }); return failedAttempt(attempts); };

    // Sign-in returns only to the routes session_http.go allows, so Setup is opened after it.
    await signIn(page, users.admin);
    await page.goto('/#/setup');
    await expect(page.locator('main h1')).toBeVisible();
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    await page.locator('main').getByRole('link', { name: text['setup.outbound.title'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/outbound-messages$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.outbound.title'], exact: true })).toBeVisible();

    // The deploy created the message, so it is on.
    const row = page.locator(`tr[data-message="${id}"]`);
    const cells = row.getByRole('cell');
    await expect(row.getByRole('rowheader')).toHaveText(run.message);
    await expect(cells.nth(0)).toHaveText('Opportunity');
    await holds(cells.nth(1), endpoint, 'the endpoint in the list');
    await holds(cells.nth(2), user, 'the user in the list');
    await expect(cells.nth(3)).toHaveText(text['setup.yes']!);
    await expect(cells.nth(4)).toHaveText('0');
    await expect(cells.nth(5)).toHaveText('0');
    const onOff = row.getByRole('switch');
    await expect(onOff).toBeChecked();

    // A record queues a delivery. Off is done at once, without a question, while the call is under way.
    record = (await (await createBrowserFixture(request, 'Opportunity', { Name: `${run.prefix} deal`, StageName: 'Prospecting', CloseDate: '2030-01-01' })).json()).id;
    await waitFor('the first request', () => listener.seen()[0]);
    await onOff.click();
    await expect(onOff).not.toBeChecked();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    const first = await refuse(1);
    await page.reload();
    await expect(cells.nth(4)).toHaveText('1');
    await expect(onOff).not.toBeChecked();
    const delivery = page.locator(`tr[data-delivery="${first!.id}"]`);
    const shown = delivery.getByRole('cell');
    await expect(delivery.getByRole('rowheader')).toHaveText(name);
    await expect(shown.nth(0).getByRole('link', { name: record, exact: true })).toHaveAttribute('href', `#/r/Opportunity/${record}`);
    await expect(shown.nth(1)).toHaveText(text['setup.outbound.state.pending']!);
    await expect(shown.nth(2)).toHaveText('1');
    await expect(shown.nth(3)).toHaveText(text['setup.outbound.whenOn']!);
    await expect(shown.nth(5)).toHaveText(text['setup.outbound.error.status']!);
    await expect(shown.nth(6)).toHaveText('500');
    await scan('list');

    // Retry makes the delivery due now. It still waits for the message.
    await delivery.getByText(text['setup.outbound.retry']!, { exact: true }).click();
    await waitFor('the retried delivery', async () => (await waiting()).find(d => d.dueAt === d.updatedAt));
    await expect(shown.nth(2)).toHaveText('1');
    expect(listener.seen().length).toBe(1);

    // On asks first and says what starts. Cancel leaves the message off.
    const question = page.getByRole('dialog', { name: `${text['setup.outbound.turnOnTitle']} ${name}`, exact: true });
    await onOff.click();
    await expect(question).toBeVisible();
    await expect(question.locator('[data-fact="fields"]')).toHaveText(FIELDS.join(', '));
    await holds(question.locator('[data-fact="endpoint"]'), endpoint, 'the endpoint in the question');
    await holds(question.locator('[data-fact="user"]'), user, 'the user in the question');
    await expect(question.locator('[data-waiting]')).toHaveText(text['setup.outbound.waitingOn.one']!.replace('{count}', '1'));
    await question.locator('footer').getByRole('button', { name: text['action.cancel'], exact: true }).click();
    await expect(question).toBeHidden();
    await expect(onOff).not.toBeChecked();
    expect((await api(request, `candidate/outboundMessages/${id}`)).sending).toBe(false);
    expect(listener.seen().length).toBe(1);

    // Confirmed, the message is on and the delivery is sent again: the same notification, one attempt more.
    await onOff.click();
    await expect(question).toBeVisible();
    await question.locator('footer').getByRole('button', { name: text['setup.outbound.turnOn'], exact: true }).click();
    await expect(question).toBeHidden();
    await expect(onOff).toBeChecked();
    await waitFor('the second request', () => listener.seen()[1]);
    await onOff.click();
    await expect(onOff).not.toBeChecked();
    await refuse(2);
    expect(listener.seen().map(r => r.body.includes(`<Notification><Id>${first!.id}</Id>`))).toEqual([true, true]);
    await page.reload();
    await expect(shown.nth(2)).toHaveText('2');
    await expect(shown.nth(3)).toHaveText(text['setup.outbound.whenOn']!);

    // The detail links its rule and downloads the WSDL.
    const rule = (await api(request, `candidate/outboundMessages/${id}`)).rules[0] as { id: string };
    await row.getByRole('link', { name: run.message, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`#/setup/outbound-messages/${id}$`));
    const detail = page.getByRole('dialog', { name: `${text['setup.outbound.detailTitle']} ${run.message}`, exact: true });
    await expect(detail).toBeVisible();
    await expect(detail.locator('[data-rules]').getByRole('link', { name: run.rule, exact: true })).toHaveAttribute('href', `#/setup/workflow-rules/${rule.id}`);
    await expect(detail.locator('[data-rules] li')).toHaveText(`${run.rule} — ${text['setup.outbound.active']}`);
    await expect(detail.getByRole('switch')).not.toBeChecked();
    await scan('detail');
    const download = page.waitForEvent('download');
    await detail.getByRole('button', { name: text['setup.outbound.download'], exact: true }).click();
    const file = await download;
    expect(file.suggestedFilename()).toBe(`${run.message}.wsdl`);
    const wsdl = readFileSync(await file.path(), 'utf8');
    expect(/^<\?xml [^>]*\?>\s*<definitions xmlns="http:\/\/schemas\.xmlsoap\.org\/wsdl\/"/.test(wsdl), 'the file starts as a WSDL').toBe(true);
    const shape = readWsdl(wsdl);
    expect(shape.endpoint === endpoint, 'the endpoint in the WSDL').toBe(true);
    expect(shape.object).toEqual(FIELDS);
    // The footer's Close; the X carries the same accessible name.
    await detail.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(detail).toBeHidden();

    // Delete asks first. It was the only delivery.
    await delivery.getByText(text['setup.delete']!, { exact: true }).click();
    const confirm = page.getByRole('dialog', { name: text['setup.outbound.deleteTitle'], exact: true });
    await expect(confirm).toBeVisible();
    await confirm.locator('footer').getByRole('button', { name: text['setup.delete'], exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(delivery).toHaveCount(0);
    await expect(page.getByText(text['setup.outbound.emptyWaiting']!, { exact: true })).toBeVisible();
    await expect(cells.nth(4)).toHaveText('0');
    expect(await waiting()).toHaveLength(0);

    const failedView = page.locator('button[data-view="failed"]');
    await failedView.click();
    await expect(failedView).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByText(text['setup.outbound.emptyFailed']!, { exact: true })).toBeVisible();
  }, async () => {
    await listener.close();
    // The file goes also when the record can't be deleted: a rule that stays active refuses every later delete of it.
    await withReportCleanup(async () => {
      if (record) await api(request, `sobjects/Opportunity/${record}`, 'DELETE');
    }, async () => {
      // An active rule can't be deleted: the file goes inactive first.
      await deploy(request, workflowZip(messageFile(run, endpoint, user, false)));
      await deploy(request, destructiveZip({ Workflow: ['Opportunity'] }));
    });
  });
});
