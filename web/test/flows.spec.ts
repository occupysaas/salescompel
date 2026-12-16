import { expect, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 66: a flow that declares itself Active is stored inactive. Setup → Flows lists it, its detail shows the real
// and the declared status, and Activate stays disabled with the support check's reason as its description.
// The flow has no FlowDefinition file, so it has no label of its own: the list and the modal title show its API name.
const flowFile = readFileSync(new URL('../../compat/fixtures/plan-66/flows/active.flow', import.meta.url), 'utf8');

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

// Temporary diagnosis: records why the journey failed before its cleanup runs, so that a test timeout during the
// cleanup cannot hide it. CI prints one masked line of at most 500 characters, so both parts are cut.
async function diagnosed(page: Page, journey: () => Promise<void>) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const stalled = new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error('journey still pending after 90 s')), 90000); });
  const flat = (text: string, max: number) => text.replace(/\u001b\[[0-9;]*m/g, '').replace(/\s+/g, ' ').trim().slice(0, max);
  try {
    await Promise.race([journey(), stalled]);
  } catch (error) {
    const { message, stack = '' } = error as Error;
    const line = /flows\.spec\.ts:(\d+)/.exec(stack)?.[1] ?? '?';
    const shown = await page.locator('li[data-version="1"]').innerText({ timeout: 5000 }).catch(() => 'no version item');
    expect.soft(false, `line ${line}: ${flat(message, 260)} PAGE: ${flat(shown, 190)}`).toBe(true);
    throw error;
  } finally {
    clearTimeout(timer);
  }
}

test('flows page journey en_US', async ({ page, request, users }) => {
  // Two metadata deploys (up to 60 s each) and the page journey: a deadline only a hang reaches.
  test.setTimeout(180000);
  const text = messagesFor('en_US');
  const fill = (key: string, values: Record<string, string | number>) =>
    Object.entries(values).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), text[key]!);
  const name = `Compat_P66_Web_${process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12)}`;
  await withReportCleanup(() => diagnosed(page, async () => {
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
    await row.getByRole('link', { name, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`#/setup/flows/${name}$`));
    const dialog = page.getByRole('dialog', { name, exact: true });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('heading', { name: text['setup.flows.versions'], exact: true })).toBeVisible();
    const version = dialog.locator('li[data-version="1"]');
    await expect(version.getByRole('heading', { name: fill('setup.flows.version', { number: 1 }), exact: true })).toBeVisible();
    // Real status Inactive; the file's own <status> shown as declared.
    await expect(fact(version, text['setup.flows.status'])).toHaveText(text['setup.flows.inactive']);
    await expect(fact(version, text['setup.flows.declared'])).toHaveText('Active');
    // Two reasons while the runtime supports nothing: the flow's type and its start element.
    const reason = fill('setup.flows.cannotActivate', { count: 2 });
    const activate = version.getByRole('button', { name: fill('setup.flows.activate', { number: 1 }), exact: true });
    await expect(activate).toBeDisabled();
    await expect(activate).toHaveAccessibleDescription(reason);
    await expect(version.getByText(reason, { exact: true })).toBeVisible();
    // No version runs, so there is nothing to deactivate.
    await expect(dialog.getByRole('button', { name: text['setup.flows.deactivate'], exact: true })).toHaveCount(0);
  }), async () => {
    await deploy(request, destructiveZip({ Flow: [name] }));
  });
});
