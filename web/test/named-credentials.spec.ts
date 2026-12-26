import { expect, type APIRequestContext } from '@playwright/test';
import { randomBytes } from 'node:crypto';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { chooseLanguage } from './helpers/header';

// Plan 104: in Setup → Named Credentials, create an External Credential with a principal on its tab, set the
// principal's password in "Edit authentication parameters" and see it as Set, with the input empty again. The secret is
// a synthetic marker, new for every run; checks report only whether it was found, never print it.
test.describe.configure({ mode: 'serial' });

const PRINCIPAL = 'Main';

async function removeExternal(request: APIRequestContext, name: string) {
  const response = await request.delete(`${process.env.CANDIDATE_URL}/services/data/v65.0/candidate/externalCredentials/${encodeURIComponent(name)}`, {
    headers: { Authorization: `Bearer ${process.env.CANDIDATE_TOKEN}` },
  });
  // 404: the journey failed before the credential was saved.
  expect([204, 404], `delete ${name}: ${response.status()}`).toContain(response.status());
}

for (const locale of ['en_US', 'iw']) test(`named credentials journey ${locale}`, async ({ page, request, users }) => {
  // Page journeys and three Setup saves: a deadline only a hang reaches.
  test.setTimeout(180_000);
  const text = messagesFor(locale);
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const name = `P104Web_${locale.replace(/_/g, '')}${suffix}`;
  const secret = `marker-${randomBytes(16).toString('hex')}`;

  await withReportCleanup(async () => {
    // Sign-in returns only to the routes session_http.go allows, so Setup is opened after it.
    await signIn(page, users.admin);
    await page.goto('/#/setup');
    await expect(page.locator('main h1')).toBeVisible();
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    await page.locator('main').getByRole('link', { name: text['setup.credentials.title'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/named-credentials$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.credentials.title'], exact: true })).toBeVisible();

    // The External Credentials tab, then New: a Basic credential with one principal.
    const tab = page.getByRole('tab', { name: text['setup.credentials.externalTab'], exact: true });
    await tab.click();
    await expect(tab).toHaveAttribute('aria-selected', 'true');
    await expect(page).toHaveURL(/#\/setup\/named-credentials\?tab=external$/);
    const panel = page.locator('[data-panel="external"]');
    await panel.getByRole('link', { name: text['setup.credentials.newExternal'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/external-credentials\/new/);
    const create = page.getByRole('dialog', { name: text['setup.credentials.newExternal'], exact: true });
    await expect(create).toBeVisible();
    await create.getByLabel(text['setup.credentials.name']!, { exact: true }).fill(name);
    await create.getByLabel(text['setup.credentials.label']!, { exact: true }).fill(`P104 Web ${locale}`);
    await create.getByLabel(text['setup.credentials.protocolLabel']!, { exact: true }).selectOption('Basic');
    await create.getByRole('button', { name: text['setup.credentials.addPrincipal'], exact: true }).click();
    await create.getByLabel(text['setup.credentials.principalName']!, { exact: true }).fill(PRINCIPAL);
    await create.locator('footer').getByRole('button', { name: text['action.save'], exact: true }).click();
    await expect(create).toBeHidden();
    const row = panel.locator(`[data-external="${name}"]`);
    await expect(row).toBeVisible();
    await expect(row.getByRole('cell')).toHaveText([`P104 Web ${locale}`, text['setup.credentials.protocol.Basic']!, '1']);

    // Its editor lists the stored principal; "Edit authentication parameters" opens the write-only inputs.
    await row.getByRole('link', { name, exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/external-credentials\/[^/]+\/edit/);
    const editor = page.getByRole('dialog', { name: `${text['setup.credentials.editExternal']} ${name}`, exact: true });
    await expect(editor).toBeVisible();
    const edit = text['setup.credentials.editSecretsNamed']!.replace('{name}', PRINCIPAL);
    await editor.getByRole('button', { name: edit, exact: true }).click();
    const secrets = page.getByRole('dialog', { name: `${text['setup.credentials.secretsTitle']} ${PRINCIPAL}`, exact: true });
    await expect(secrets).toBeVisible();
    const password = secrets.locator('[data-secret="Password"]');
    const username = secrets.locator('[data-secret="Username"]');
    await expect(password.locator('[data-state]')).toHaveText(text['setup.credentials.secretNotSet']!);
    await expect(username.locator('[data-state]')).toHaveText(text['setup.credentials.secretNotSet']!);
    const input = password.locator('input[type=password]');
    await expect(input).toHaveValue('');
    await input.fill(secret);
    await secrets.locator('footer').getByRole('button', { name: text['action.save'], exact: true }).click();
    await expect(secrets.locator('[data-saved]')).toHaveText(text['setup.credentials.secretsSaved']!);
    await expect(password.locator('[data-state]')).toHaveText(text['setup.credentials.secretSet']!);
    await expect(username.locator('[data-state]')).toHaveText(text['setup.credentials.secretNotSet']!);
    // The input is empty again and nothing on the page or in the answer holds the secret.
    await expect(input).toHaveValue('');
    expect((await page.content()).includes(secret), 'the page holds the secret').toBe(false);
    const stored = await api(request, `candidate/externalCredentials/${encodeURIComponent(name)}`);
    expect(JSON.stringify(stored).includes(secret), 'the Setup answer holds the secret').toBe(false);
    expect(stored.principals.map((p: { name: string; secrets: { name: string; set: boolean }[] }) =>
      [p.name, p.secrets.filter(s => s.set).map(s => s.name)])).toEqual([[PRINCIPAL, ['Password']]]);

    await secrets.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(secrets).toBeHidden();
    await editor.locator('footer').getByRole('button', { name: text['action.cancel'], exact: true }).click();
    await expect(editor).toBeHidden();
  }, () => removeExternal(request, name));
});
