import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Locator } from '@playwright/test';
import { api, messagesFor, signIn, save, test } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { processFiles } from '../../compat/clients/node/src/candidate-process-steps.ts';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 74: an admin finds an inactive process in Setup → Flows, activates it, then edits an Opportunity on its page so
// that it meets the process's criteria, and sees the field that the process set.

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

// The <dd> that follows a <dt> with exactly this text.
const exactly = (text: string) => new RegExp('^\\s*' + text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*$');
const fact = (scope: Locator, label: string) => scope.locator('dt').filter({ hasText: exactly(label) }).locator('xpath=following-sibling::dd[1]');

test('processes journey en_US', async ({ page, request, users }) => {
  // Three metadata deploys (up to 60 s each) and the page journey: a deadline only a hang reaches.
  test.setTimeout(300000);
  const text = messagesFor('en_US');
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const names = { process: `Compat_P74_Web_${suffix}`, flow: `Compat_P74_Web_Follow_${suffix}`, prefix: `P74 Web ${suffix}` };
  const label = `P74 Web Deal ${suffix}`;
  const deal = `${names.prefix} deal`;
  let record = '';
  const scan = async (step: string) => {
    await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
    const results = await new AxeBuilder({ page }).analyze();
    await test.info().attach(`processes-axe-${step}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
    const failures = results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  };
  await withReportCleanup(async () => {
    // The process is deployed as a draft; the flow it launches is active.
    const files = processFiles(names);
    const path = `flows/${names.process}.flow`;
    for (const part of ['<status>Active</status>', '<label>P74 Acceptance Deal</label>']) expect(files[path]!.split(part)).toHaveLength(2);
    files[path] = files[path]!.replace('<status>Active</status>', '<status>Draft</status>').replace('<label>P74 Acceptance Deal</label>', `<label>${label}</label>`);
    await deploy(request, deployZip({ Flow: [names.process, names.flow] }, files));
    record = (await (await createBrowserFixture(request, 'Opportunity', { Name: deal, StageName: 'Propose', CloseDate: '2030-01-01' })).json()).id;

    await signIn(page, users.admin);
    await page.goto('/#/setup/flows');
    const row = page.getByRole('row').filter({ hasText: names.process });
    await expect(row.getByRole('cell')).toHaveText([names.process, text['setup.flows.processType.Workflow']!, text['setup.flows.none']!, '1']);
    await scan('list');
    await row.getByRole('link', { name: label, exact: true }).click();
    const dialog = page.getByRole('dialog', { name: label, exact: true });
    await expect(dialog).toBeVisible();
    await expect(fact(dialog, text['setup.flows.type']!)).toHaveText(text['setup.flows.processType.Workflow']!);
    const version = dialog.locator('li[data-version="1"]');
    const status = fact(version, text['setup.flows.status']!);
    await expect(status).toHaveText(text['setup.flows.inactive']!);
    await version.getByRole('button', { name: text['setup.flows.activate']!.replace('{number}', '1'), exact: true }).click();
    await expect(status).toHaveText(text['setup.flows.active']!, { timeout: 60000 });
    await scan('detail');
    // The footer's Close; the X carries the same accessible name.
    await dialog.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(row.getByRole('cell').nth(2)).toHaveText('1');

    await page.goto(`/#/r/Opportunity/${record}`);
    const opportunity = page.getByRole('dialog', { name: deal, exact: true });
    await expect(opportunity).toBeVisible();
    const nextStep = fact(opportunity, 'Next Step');
    await expect(nextStep).not.toContainText('Send the proposal');
    await opportunity.getByRole('link', { name: text['record.edit'], exact: true }).click();
    const form = page.getByRole('dialog', { name: 'Edit record Opportunity', exact: true });
    await form.getByLabel('Stage', { exact: true }).selectOption('Qualify');
    await save(page);
    await expect(nextStep).toHaveText('Send the proposal');
    await expect(fact(opportunity, 'Description')).toHaveText('Noted by the launched flow');
  }, async () => {
    // The record goes first: a process with scheduled actions can't be deleted. Nor can an active one, so an empty
    // definition deactivates both.
    if (record) await api(request, `sobjects/Opportunity/${record}`, 'DELETE');
    const flows = [names.process, names.flow];
    await deploy(request, deployZip({ FlowDefinition: flows }, Object.fromEntries(flows.map(name => [`flowDefinitions/${name}.flowDefinition`, wrap('FlowDefinition', '')]))));
    await deploy(request, destructiveZip({ Flow: flows, FlowDefinition: flows }));
  });
});
