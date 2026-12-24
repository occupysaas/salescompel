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
export async function api(request: APIRequestContext, path: string, method = 'GET', data?: unknown, token = process.env.CANDIDATE_TOKEN) {
  const response = await request.fetch(`${process.env.CANDIDATE_URL}/services/data/v65.0/${path}`, {
    method, data, headers: { Authorization: `Bearer ${token}` },
  });
  expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);
  return response.status() === 204 ? undefined : response.json();
}
// Saves the topmost form modal (its footer Save submits the form) and waits for the record detail it returns to.
export async function save(page: Page) {
  await page.getByRole('dialog').last().locator('footer button[type=submit]').click();
  await expect(page).toHaveURL(/#\/r\/[^/]+\/[A-Za-z0-9]{18}$/);
  await expect(page.locator('[aria-busy=true]')).toHaveCount(0);
}
// Deletes the open record: its delete confirmation opens over the record modal, and Delete closes to the page.
export async function remove(page: Page) {
  await page.getByRole('dialog').last().locator('[data-action="delete"]').click();
  await expect(page.getByRole('dialog')).toHaveCount(2);
  await page.getByRole('dialog').last().getByRole('button').last().click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page).not.toHaveURL(/#\/r\/[^/]+\/[A-Za-z0-9]{18}$/);
}
// A fresh load of an app route (a deep link), not an in-app navigation from the current page.
export async function openFresh(page: Page, route: string) {
  await page.goto('about:blank');
  await page.goto('/' + route);
}
export async function screenshots(page: Page, name: string) {
  for (const theme of ['light', 'dark']) {
    if (await page.locator('.p-preferences select').count()) {
      await page.locator('.p-preferences select').nth(1).selectOption(theme);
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

export function candidateTenant(): string {
  const scratch = dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!);
  return JSON.parse(readFileSync(join(scratch, 'principals.json'), 'utf8')).tenants.first;
}

export function tenantAdmin(kind: 'person' | 'email'): { admin: Login; token: string } {
  const run = process.env.CANDIDATE_RUN_ID!;
  // A retry gets a new tenant: provisioning the same id twice fails.
  const tenant = '00D' + run.slice(0, 4) + randomBytes(4).toString('hex') + (kind === 'person' ? 'LWA' : 'LXA');
  const token = randomBytes(32).toString('hex');
  owner(['provision'], {
    SALESCOMPEL_TENANT: tenant, SALESCOMPEL_USER: '005000000000001AAA',
    SALESCOMPEL_ROLE: 'admin', SALESCOMPEL_TOKEN: token,
  });
  if (kind === 'person') owner(['person-accounts', 'enable', '--tenant', tenant]);
  const username = `${kind}-${run}-${randomBytes(4).toString('hex')}@example.invalid`;
  const password = 'P78!' + randomBytes(24).toString('hex');
  const id = owner(['user', 'create'], {
    SALESCOMPEL_TENANT: tenant, SALESCOMPEL_USERNAME: username, SALESCOMPEL_PASSWORD: password,
    SALESCOMPEL_PROFILE: 'System Administrator',
  });
  const path = join(dirname(process.env.CANDIDATE_FIXTURE_JOURNAL!), 'principals.json');
  const retained = JSON.parse(readFileSync(path, 'utf8'));
  retained.users.push(id);
  writeFileSync(path, JSON.stringify(retained), { mode: 0o600 });
  return { admin: { username, password, id }, token };
}
