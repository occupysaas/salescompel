import AxeBuilder from '@axe-core/playwright';
import { expect, type APIRequestContext, type Locator } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 73: an admin opens Workflow rules from Setup, reads a deployed rule with its actions, deactivates it and
// activates it again.
const template = readFileSync(new URL('../../compat/fixtures/plan-73/acceptance/Opportunity.workflow', import.meta.url), 'utf8');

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

const rulesZip = (text: string) => deployZip({ Workflow: ['Opportunity'] }, { 'workflows/Opportunity.workflow': text });

// The <dd> that follows a <dt> with exactly this text.
const exactly = (text: string) => new RegExp('^\\s*' + text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*$');
const fact = (scope: Locator, label: string) => scope.locator('dt').filter({ hasText: exactly(label) }).locator('xpath=following-sibling::dd[1]');

test('workflow rules journey en_US', async ({ page, request, users }) => {
  // Three metadata deploys and two activation jobs (up to 60 s each): a deadline only a hang reaches.
  test.setTimeout(360000);
  const job = { timeout: 60000 };
  const text = messagesFor('en_US');
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const rule = `Compat_P73_Web_${suffix}`;
  const prefix = `P73 Web ${suffix}`;
  const file = template.replaceAll('{{RULE}}', rule).replaceAll('{{PREFIX}}', prefix);
  const scan = async (label: string) => {
    await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
    const results = await new AxeBuilder({ page }).analyze();
    await test.info().attach(`workflow-rules-axe-${label}`, { body: JSON.stringify(results, null, 2), contentType: 'application/json' });
    const failures = results.violations.filter(v => v.impact === 'serious' || v.impact === 'critical');
    expect(failures, JSON.stringify(failures, null, 2)).toEqual([]);
  };
  await withReportCleanup(async () => {
    await deploy(request, rulesZip(file));
    await signIn(page, users.admin);
    await page.goto('/#/setup');
    await page.locator('main').getByRole('link', { name: text['setup.workflow.title'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/workflow-rules$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.workflow.title'], exact: true })).toBeVisible();
    const row = page.getByRole('row').filter({ hasText: rule });
    await expect(row).toHaveCount(1);
    await expect(row.getByRole('cell')).toHaveText(['Opportunity', text['setup.yes'], text['setup.assignmentRules.canRun']]);
    await scan('list');

    await row.getByRole('link', { name: rule, exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/workflow-rules\/[^/?]+$/);
    const dialog = page.getByRole('dialog', { name: rule, exact: true });
    await expect(dialog).toBeVisible();
    const active = fact(dialog, text['setup.assignmentRules.active']);
    await expect(active).toHaveText(text['setup.yes']);
    await expect(fact(dialog, text['setup.workflow.triggerLabel'])).toHaveText(text['setup.workflow.trigger.onCreateOrTriggeringUpdate']);
    await expect(dialog.locator('ol')).toContainText(prefix);
    await expect(dialog.getByRole('heading', { name: text['setup.workflow.immediate'], exact: true })).toBeVisible();
    const timed = text['setup.workflow.after'].replace('{interval}', text['setup.workflow.hours.one'].replace('{count}', '1'))
      .replace('{source}', text['setup.workflow.ruleRuns']);
    await expect(dialog.getByRole('heading', { name: timed, exact: true })).toBeVisible();
    for (const action of ['Next_Step', 'Call', 'Reminder'])
      await expect(dialog.getByRole('listitem').filter({ hasText: `${rule}_${action}` })).toHaveCount(1);
    await expect(dialog.getByText(text['setup.flows.scheduledEmpty'], { exact: true })).toBeVisible();
    await scan('detail');

    // Each change is a job of the metadata worker.
    const activate = dialog.getByRole('button', { name: text['setup.assignmentRules.activate'], exact: true });
    const deactivate = dialog.getByRole('button', { name: text['setup.assignmentRules.deactivate'], exact: true });
    await expect(activate).toHaveCount(0);
    await deactivate.click();
    await expect(active).toHaveText(text['setup.no'], job);
    await expect(deactivate).toHaveCount(0);
    await activate.click();
    await expect(active).toHaveText(text['setup.yes'], job);
    await expect(deactivate).toBeVisible();
    // The footer's Close; the X carries the same accessible name.
    await dialog.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(row.getByRole('cell').nth(1)).toHaveText(text['setup.yes']);
  }, async () => {
    // An active rule can't be deleted: the file goes inactive first.
    await deploy(request, rulesZip(file.replace('<active>true</active>', '<active>false</active>')));
    await deploy(request, destructiveZip({ Workflow: ['Opportunity'] }));
  });
});
