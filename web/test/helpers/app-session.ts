import { expect, type Page, type APIRequestContext } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { randomBytes } from 'node:crypto';
import { test as fixtures } from './candidate-fixtures';

type Principal = 'admin' | 'restricted' | 'other';
export interface Login { username: string; password: string; id: string }
export interface AppUsers { admin: Login; restricted: Login; other: Login }
export function owner(args: string[], env: NodeJS.ProcessEnv = {}) {
  const scratch = dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!);
  return execFileSync(join(scratch, 'salescompel'), args, {
    cwd: resolve('..'), env: { ...process.env, ...env }, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'],
  }).trim();
}
export const test = fixtures.extend<{}, { users: AppUsers }>({
  users: [async ({}, use) => {
    const scratch = dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!);
    const path = join(scratch, 'principals.json');
    const retained = JSON.parse(readFileSync(path, 'utf8'));
    const users = {} as AppUsers;
    for (const principal of ['admin', 'restricted', 'other'] as Principal[]) {
      const username = `p36-${process.env.CANDIDATE_RUN_ID}-${principal}-${randomBytes(4).toString("hex")}@example.invalid`;
      const password = 'P36!' + randomBytes(24).toString('hex');
      const id = owner(['user', 'create'], {
        SALESCOMPEL_TENANT: principal === 'other' ? retained.tenants.other : retained.tenants.first,
        SALESCOMPEL_USERNAME: username, SALESCOMPEL_PASSWORD: password,
        SALESCOMPEL_PROFILE: principal === 'restricted' ? 'Standard User' : 'System Administrator',
      });
      retained.users.push(id);
      writeFileSync(path, JSON.stringify(retained), { mode: 0o600 });
      users[principal] = { username, password, id };
    }
    await use(users);
  }, { scope: 'worker' }],
});
export async function signIn(page: Page, user: Login, route = '#/') {
  await page.goto('/candidate/session/start?return=' + encodeURIComponent(route));
  await page.getByLabel('Username', { exact: true }).fill(user.username);
  await page.getByLabel('Password', { exact: true }).fill(user.password);
  await page.getByRole('button', { name: 'Allow', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(route.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '$'));
  await expect(page.locator('main h1')).toBeVisible();
}
export async function api(request: APIRequestContext, path: string, method = 'GET', data?: unknown) {
  const response = await request.fetch(`${process.env.CANDIDATE_URL}/services/data/v65.0/${path}`, {
    method, data, headers: { Authorization: `Bearer ${process.env.CANDIDATE_TOKEN}` },
  });
  expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);
  return response.status() === 204 ? undefined : response.json();
}
export async function save(page: Page) {
  await page.locator('form button[type=submit]').click();
  await expect(page).toHaveURL(/#\/r\/[^/]+\/[A-Za-z0-9]{18}$/);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
}
export async function remove(page: Page) {
  await page.locator('.p-title > button').click();
  await page.getByRole('dialog').getByRole('button').last().click();
  await expect(page).toHaveURL(/#\/o\/[^/]+$/);
}
export async function screenshots(page: Page, name: string) {
  for (const theme of ['light', 'dark']) {
    if (await page.locator('header select').count()) {
      await page.locator('header select').nth(1).selectOption(theme);
    } else {
      await page.evaluate(value => localStorage.setItem('salescompel.theme', value), theme);
      await page.reload();
      await expect(page.locator('main h1')).toBeVisible();
    }
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await page.screenshot({ path: test.info().outputPath(`${name}-${theme}.png`), fullPage: true });
  }
}

export function messagesFor(locale: string): Record<string, string> {
  const read = (code: string) => JSON.parse(readFileSync(new URL(`../../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
  return { ...read('en_US'), ...read(locale) };
}

/** A password user on this profile in the first tenant, retained like the users above. */
export function createUser(profile: string, tag: string): Login {
  const username = `${tag}-${process.env.CANDIDATE_RUN_ID}-${randomBytes(4).toString('hex')}@example.invalid`;
  const password = 'P37!' + randomBytes(24).toString('hex');
  const id = owner(['user', 'create'], {
    SALESCOMPEL_TENANT: candidateTenant(), SALESCOMPEL_USERNAME: username,
    SALESCOMPEL_PASSWORD: password, SALESCOMPEL_PROFILE: profile, SALESCOMPEL_ROLE: '',
  });
  const path = join(dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!), 'principals.json');
  const retained = JSON.parse(readFileSync(path, 'utf8'));
  retained.users.push(id);
  writeFileSync(path, JSON.stringify(retained), { mode: 0o600 });
  return { id, username, password };
}

export function candidateTenant(): string {
  const scratch = dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!);
  return JSON.parse(readFileSync(join(scratch, 'principals.json'), 'utf8')).tenants.first;
}
