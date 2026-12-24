import { randomBytes } from 'node:crypto';
import { dirname, join } from 'node:path';
import { expect, type Page } from '@playwright/test';
import { test, owner, candidateTenant, messagesFor } from './helpers/app-session';
import { startZeroauthy, type Person, type Zeroauthy } from './helpers/zeroauthy';

// Signing in through a real OpenID Connect provider (Plan 124). The server
// knows the client secret and trusts the run's certificate from its start.
const text = messagesFor('en_US');
const run = process.env.CANDIDATE_RUN_ID!;
// Playwright loads this file again after a failure, when the first addresses are taken.
const people = `${run}-${randomBytes(3).toString('hex')}`;
const known: Person = { email: `Known-${people}@example.test`, password: 'P124!' + randomBytes(18).toString('hex'), verified: true };
const stranger: Person = { ...known, email: `stranger-${people}@example.test` };
const unverified: Person = { ...known, email: `unverified-${people}@example.test`, verified: false };
let provider: Zeroauthy | undefined;

test.beforeAll(async ({ users }) => {
  test.setTimeout(240000); // the first run downloads the image
  const scratch = dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!);
  provider = await startZeroauthy({
    name: `sc-zeroauthy-${run}-${randomBytes(3).toString('hex')}`, port: 58444, cert: join(scratch, 'cert.pem'), key: join(scratch, 'key.pem'),
    clientId: 'salescompel', secret: process.env.CANDIDATE_SIGN_IN_SECRET!,
    callback: `${process.env.CANDIDATE_URL}/services/authcallback/zeroauthy`, people: [known, stranger, unverified],
  });
  const tenant = candidateTenant();
  owner(['auth-provider', 'set', '--tenant', tenant, '--name', 'zeroauthy', '--label', 'Zeroauthy', '--issuer', provider.issuer,
    '--client-id', 'salescompel', '--match', 'email']);
  // The addresses differ in case on purpose.
  const federate = (username: string, id: string) =>
    owner(['user', 'set-federation-id'], { SALESCOMPEL_TENANT: tenant, SALESCOMPEL_USERNAME: username, SALESCOMPEL_FEDERATION_ID: id });
  federate(users.admin.username, known.email.toLowerCase());
  federate(users.restricted.username, unverified.email);
});
test.afterAll(() => {
  try {
    owner(['auth-provider', 'remove', '--tenant', candidateTenant(), '--name', 'zeroauthy']);
  } finally { provider?.stop(); }
});

async function signInAt(page: Page, person: Person) {
  await page.goto('/candidate/session/start?return=' + encodeURIComponent('#/o/Account'));
  await page.getByRole('button', { name: text['oauth.provider']!.replace('{provider}', 'Zeroauthy'), exact: true }).click();
  await expect(page).toHaveURL(/^https:\/\/127\.0\.0\.1:58444\/u\/login/);
  await page.locator('#username').fill(person.email);
  await page.locator('#password').fill(person.password);
  await page.locator('button[type=submit]').first().click();
}

test('sign-in provider journey', async ({ page, users }) => {
  await signInAt(page, known);
  await expect(page).toHaveURL(new RegExp('^' + process.env.CANDIDATE_URL + '/#/o/Account$'));
  await expect(page.locator('main h1')).toBeVisible();
  // The session is that of the user with this Federation ID.
  const id = await page.evaluate(async () => {
    const token = await (await fetch('/candidate/session/token', { method: 'POST', headers: { 'X-SalesCompel-Session': '1' } })).json();
    const who = await fetch('/services/oauth2/userinfo', { headers: { Authorization: 'Bearer ' + token.accessToken } });
    return (await who.json()).user_id as string;
  });
  expect(id).toBe(users.admin.id);
  // A reload keeps it.
  await page.reload();
  await expect(page.locator('main h1')).toBeVisible();
});

for (const [name, person] of [['without a user', stranger], ['with an unverified address', unverified]] as const) {
  test(`sign-in provider refuses a person ${name}`, async ({ page }) => {
    await signInAt(page, person);
    await expect(page.getByRole('alert')).toHaveText(text['oauth.providerFailed']!);
    await expect(page).toHaveURL(new RegExp('^' + process.env.CANDIDATE_URL + '/services/authcallback/zeroauthy'));
    await expect(page.locator('body')).not.toContainText(person.email);
  });
}
