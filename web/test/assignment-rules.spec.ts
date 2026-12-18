import { expect, type APIRequestContext, type Locator } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { api, messagesFor, save, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { destructiveZip, storedZip } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 76: an active Lead assignment rule, deployed for the run, shows in Setup → Assignment rules with its entry,
// and a Lead created in the app with the form's assignment box checked gets the rule's assignee as its owner.
const fixture = (path: string) => readFileSync(new URL(`../../compat/fixtures/plan-76/${path}`, import.meta.url), 'utf8');
const rulesTemplate = fixture('assignmentRules/Lead.assignmentRules');
const manifest = fixture('package.xml');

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

const xml = (value: string) => value.replace(/[&<>"']/g, ch => `&#${ch.charCodeAt(0)};`);
const rulesZip = (text: string) => storedZip({ 'package.xml': manifest, 'assignmentRules/Lead.assignmentRules': text });

// The <dd> that follows a <dt> with exactly this text.
const exactly = (text: string) => new RegExp('^\\s*' + text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*$');
const fact = (scope: Locator, label: string) => scope.locator('dt').filter({ hasText: exactly(label) }).locator('xpath=following-sibling::dd[1]');

test('assignment rules journey en_US', async ({ page, request, users }) => {
  // Up to three metadata deploys (60 s each) and the page journey: a deadline only a hang reaches.
  test.setTimeout(240000);
  const text = messagesFor('en_US');
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const rule = `Compat_P76_Web_${suffix}`;
  const company = `Compat P76 Web ${suffix}`;
  const lastName = `${company} lead`;
  // The assignee is the run's Standard User, who can read leads (D76-13).
  const rules = rulesTemplate.replaceAll('{{RULE}}', xml(rule)).replaceAll('{{ASSIGNEE}}', xml(users.restricted.username))
    .replaceAll('{{COMPANY}}', xml(company));
  const leads: string[] = [];
  await withReportCleanup(async () => {
    await deploy(request, rulesZip(rules));
    // Sign-in returns only to the routes session_http.go allows (no setup page), so open the page after it.
    await signIn(page, users.admin);
    await page.goto('/#/setup/assignment-rules');
    await expect(page).toHaveURL(/#\/setup\/assignment-rules$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.assignmentRules.title'], exact: true })).toBeVisible();
    // The list: active, declared active, one entry.
    const row = page.getByRole('row').filter({ hasText: rule });
    await expect(row).toHaveCount(1);
    await expect(row.getByRole('cell')).toHaveText([text['setup.yes'], text['setup.yes'], '1']);
    await row.getByRole('link', { name: rule, exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/assignment-rules\/01Q[A-Za-z0-9]+$/);
    const dialog = page.getByRole('dialog', { name: rule, exact: true });
    await expect(dialog).toBeVisible();
    await expect(fact(dialog, text['setup.assignmentRules.active'])).toHaveText(text['setup.yes']);
    await expect(fact(dialog, text['setup.assignmentRules.declared'])).toHaveText(text['setup.yes']);
    await expect(dialog.getByText(text['setup.assignmentRules.canRun'], { exact: true })).toBeVisible();
    // The one entry: a user assignee and the Company criterion.
    const entry = dialog.locator('li[data-entry="1"]');
    await expect(entry.getByRole('heading', { name: text['setup.assignmentRules.entry'].replace('{order}', '1'), exact: true })).toBeVisible();
    await expect(fact(entry, text['setup.assignmentRules.assignedTo'])).not.toBeEmpty();
    await expect(fact(entry, text['setup.assignmentRules.assigneeType'])).toHaveText(text['setup.assignmentRules.typeUser']);
    await expect(fact(entry, text['setup.assignmentRules.criteria'])).toContainText(company);
    // An active rule can be deactivated, not activated.
    await expect(dialog.getByRole('button', { name: text['setup.assignmentRules.deactivate'], exact: true })).toBeVisible();
    await expect(dialog.getByRole('button', { name: text['setup.assignmentRules.activate'], exact: true })).toHaveCount(0);
    // The footer's Close; the X carries the same accessible name.
    await dialog.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(dialog).toBeHidden();

    // A Lead created with the box checked: the rule's assignee becomes its owner.
    await page.goto('/#/o/Lead/new');
    // RecordForm names its dialog by the title and the object's label (Lead's label is "Lead").
    const form = page.getByRole('dialog', { name: `${text['editor.new']} Lead`, exact: true });
    await form.locator('[data-field=LastName]').fill(lastName);
    await form.locator('[data-field=Company]').fill(company);
    const box = form.getByLabel(text['record.assignRule'], { exact: true });
    await expect(box).not.toBeChecked();
    await box.check();
    await save(page);
    const id = page.url().split('/').at(-1)!;
    leads.push(id);
    const lead = page.getByRole('dialog', { name: lastName, exact: true });
    await expect(lead).toBeVisible();
    await expect(lead.locator(`a[href="#/r/User/${users.restricted.id}"]`).first()).toBeVisible();
    const stored = await api(request, `query?q=${encodeURIComponent(`SELECT OwnerId FROM Lead WHERE Id = '${id}'`)}`);
    expect(stored.records).toHaveLength(1);
    expect(stored.records[0].OwnerId).toBe(users.restricted.id);
  }, async () => {
    // Also every Lead with the run's Company, so one created when save() failed before its id was kept is removed.
    const soql = `SELECT Id FROM Lead WHERE Company = '${company.replaceAll("'", "\\'")}'`;
    const found = await api(request, `query?q=${encodeURIComponent(soql)}`);
    const ids = new Set([...leads, ...found.records.map((record: { Id: string }) => record.Id)]);
    for (const id of ids) await api(request, `sobjects/Lead/${id}`, 'DELETE');
    // An active rule can't be deleted: the file goes inactive first.
    await deploy(request, rulesZip(rules.replaceAll('<active>true</active>', '<active>false</active>')));
    await deploy(request, destructiveZip({ AssignmentRules: ['Lead'] }));
  });
});
