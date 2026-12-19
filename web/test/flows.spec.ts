import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Locator } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 66: a flow that declares itself Active is stored inactive. Setup → Flows lists it, its detail shows the real
// and the declared status, and Activate stays disabled with the support check's reason as its description.
// The flow has no FlowDefinition file, so the list link and the modal title show its latest version's label.
const flowFile = readFileSync(new URL('../../compat/fixtures/plan-66/flows/active.flow', import.meta.url), 'utf8');
const label = 'Compat P66 Declared Active'; // the <label> in active.flow

// Deploys over the REST endpoint and waits for the result.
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

// The <dd> that follows a <dt> with exactly this text.
const exactly = (text: string) => new RegExp('^\\s*' + text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*$');
const fact = (scope: Locator, label: string) => scope.locator('dt').filter({ hasText: exactly(label) }).locator('xpath=following-sibling::dd[1]');

test('flows page journey en_US', async ({ page, request, users }) => {
  // Two metadata deploys (up to 60 s each) and the page journey: a deadline only a hang reaches.
  test.setTimeout(180000);
  const text = messagesFor('en_US');
  const fill = (key: string, values: Record<string, string | number>) =>
    Object.entries(values).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), text[key]!);
  const name = `Compat_P66_Web_${process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12)}`;
  await withReportCleanup(async () => {
    await deploy(request, deployZip({ Flow: [name] }, { [`flows/${name}.flow`]: flowFile }));
    // Sign-in returns only to the routes session_http.go allows (no setup page), so open the page after it.
    await signIn(page, users.admin);
    await page.goto('/#/setup/flows');
    await expect(page).toHaveURL(/#\/setup\/flows$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.flows.title'], exact: true })).toBeVisible();
    // The list: API name, type, active version (none) and latest version (1).
    const row = page.getByRole('row').filter({ hasText: name });
    await expect(row).toHaveCount(1);
    await expect(row.getByRole('cell')).toHaveText([name, 'AutoLaunchedFlow', text['setup.flows.none'], '1']);
    const link = row.getByRole('link', { name: label, exact: true });
    await expect(link).toBeVisible();
    await link.click();
    await expect(page).toHaveURL(new RegExp(`#/setup/flows/${name}$`));
    const dialog = page.getByRole('dialog', { name: label, exact: true });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('heading', { name: text['setup.flows.versions'], exact: true })).toBeVisible();
    const version = dialog.locator('li[data-version="1"]');
    await expect(version.getByRole('heading', { name: fill('setup.flows.version', { number: 1 }), exact: true })).toBeVisible();
    // Real status Inactive; the file's own <status> shown as declared.
    await expect(fact(version, text['setup.flows.status'])).toHaveText(text['setup.flows.inactive']);
    await expect(fact(version, text['setup.flows.declared'])).toHaveText('Active');
    // One reason: the screen, which no runtime runs yet (the flow is autolaunched and its start is supported).
    const reason = fill('setup.flows.cannotActivate', { count: 1 });
    const activate = version.getByRole('button', { name: fill('setup.flows.activate', { number: 1 }), exact: true });
    await expect(activate).toBeDisabled();
    await expect(activate).toHaveAccessibleDescription(reason);
    await expect(version.getByText(reason, { exact: true })).toBeVisible();
    // No version runs, so there is nothing to deactivate.
    await expect(dialog.getByRole('button', { name: text['setup.flows.deactivate'], exact: true })).toHaveCount(0);
  }, async () => {
    await deploy(request, destructiveZip({ Flow: [name] }));
  });
});

// Plan 71: a flow that refuses a save leaves an entry in Setup → Failed flow interviews. An admin opens it from Setup,
// reads which element failed and deletes it.
const failingFlow = readFileSync(new URL('../../compat/fixtures/plan-71/acceptance/P71_Failing.flow-meta.xml', import.meta.url), 'utf8');

test('failed flow interviews journey en_US', async ({ page, request, users }) => {
  // Three metadata deploys (up to 60 s each) and the page journey: a deadline only a hang reaches.
  test.setTimeout(240000);
  const text = messagesFor('en_US');
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const name = `Compat_P71_Web_${suffix}`;
  const log = `candidate/flowFailures?flow=${name}`;
  const scan = async (label: string) => {
    await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
    const results = await new AxeBuilder({ page }).analyze();
    await test.info().attach(`flow-failures-axe-${label}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
    const failures = results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  };
  await withReportCleanup(async () => {
    // The file says Active, so deploying it activates it. Its entry condition matches only names that start with "P71 Fail".
    await deploy(request, deployZip({ Flow: [name] }, { [`flows/${name}.flow`]: failingFlow }));
    const refused = await request.post(`${process.env.CANDIDATE_URL}/services/data/v65.0/sobjects/Opportunity`, {
      headers: { Authorization: `Bearer ${process.env.CANDIDATE_TOKEN}` },
      data: { Name: `P71 Fail Web ${suffix}`, StageName: 'Prospecting', CloseDate: '2027-01-01' },
    });
    expect(refused.status()).toBe(400);

    await signIn(page, users.admin);
    await page.goto('/#/setup');
    await page.locator('main').getByRole('link', { name: text['setup.flowFailures.title'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/flow-failures$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.flowFailures.title'], exact: true })).toBeVisible();
    // Other flows of the run may have failed too.
    const row = page.getByRole('row').filter({ hasText: name });
    await expect(row).toHaveCount(1);
    await expect(row.getByRole('cell', { name: 'Create_Contact', exact: true })).toBeVisible();
    await scan('list');

    await row.getByRole('link').click();
    await expect(page).toHaveURL(/#\/setup\/flow-failures\/[A-Za-z0-9]{18}$/);
    const detail = page.getByRole('dialog', { name: `${text['setup.flowFailures.detailTitle']} ${name}`, exact: true });
    await expect(detail).toBeVisible();
    await expect(fact(detail, text['setup.flowFailures.element'])).toHaveText('Create_Contact');
    await expect(fact(detail, text['setup.flowFailures.code'])).toHaveText('REQUIRED_FIELD_MISSING');
    await expect(fact(detail, text['setup.flowFailures.message'])).toContainText('[LastName]');
    await expect(fact(detail, text['setup.flowFailures.sourceLabel'])).toHaveText(text['setup.flowFailures.source.after-save']);
    await scan('detail');
    // The footer's Close; the X carries the same accessible name.
    await detail.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(detail).toBeHidden();

    // Delete asks first.
    await row.getByRole('button').click();
    const confirm = page.getByRole('dialog', { name: text['setup.flowFailures.deleteTitle'], exact: true });
    await expect(confirm).toBeVisible();
    await expect(confirm).toContainText(name);
    await confirm.locator('footer').getByRole('button', { name: text['setup.delete'], exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(row).toHaveCount(0);
    expect(await api(request, log)).toEqual({ items: [], more: false });
  }, async () => {
    // An active flow can't be deleted: an empty definition deactivates it first. Its log entries go with it.
    await deploy(request, deployZip({ FlowDefinition: [name] }, { [`flowDefinitions/${name}.flowDefinition`]: wrap('FlowDefinition', '') }));
    await deploy(request, destructiveZip({ Flow: [name], FlowDefinition: [name] }));
  });
});
