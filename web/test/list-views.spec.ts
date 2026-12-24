import { expect } from '@playwright/test';
import { test, signIn } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { chooseLanguage, signOut } from './helpers/header';

test('list view sharing journey', async ({ page, request, users }) => {
  const name = `p42browser${process.env.CANDIDATE_RUN_ID}`;
  for (const [suffix, stage] of [['A', 'Qualify'], ['Z', 'Qualify'], ['Excluded', 'Propose']]) {
    await createBrowserFixture(request, 'Opportunity', {
      Name: `${name} ${suffix}`, StageName: stage!, CloseDate: '2026-12-31', OwnerId: users.restricted.id,
    });
  }
  await signIn(page, users.admin, '#/o/Opportunity');
  await chooseLanguage(page, 'en_US');
  await page.getByRole('button', { name: 'New view', exact: true }).click();
  const editor = page.getByRole('dialog', { name: 'New view', exact: true });
  await expect(editor).toBeVisible();
  await expect(page).toHaveURL(/viewEditor=new/);
  await editor.getByLabel('View name', { exact: true }).fill(name);
  await editor.getByLabel('API name', { exact: true }).fill(`P42_${process.env.CANDIDATE_RUN_ID}`);
  await editor.getByLabel('Visibility', { exact: true }).selectOption('Everyone');
  await editor.getByRole('button', { name: 'Add filter', exact: true }).click();
  const stage = editor.getByRole('group', { name: 'Filter 1', exact: true });
  await stage.getByLabel('Field', { exact: true }).selectOption('StageName');
  await stage.getByLabel('Operator', { exact: true }).selectOption('equals');
  await stage.getByRole('checkbox', { name: 'Qualify', exact: true }).check();
  await editor.getByRole('button', { name: 'Add filter', exact: true }).click();
  const prefix = editor.getByRole('group', { name: 'Filter 2', exact: true });
  await prefix.getByLabel('Field', { exact: true }).selectOption('Name');
  await prefix.getByLabel('Operator', { exact: true }).selectOption('startsWith');
  await prefix.getByLabel('Value', { exact: true }).fill(name);
  await editor.getByLabel('Sort by', { exact: true }).selectOption('Name');
  await editor.getByLabel('Sort direction', { exact: true }).selectOption('DESC');
  await editor.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(editor).not.toBeVisible();
  await expect(page).not.toHaveURL(/viewEditor/);
  const picker = page.getByLabel('List view', { exact: true });
  // Saving closes the editor before the view list reloads, so the picker can
  // still hold the previous (built-in) view. Read the new view's own option.
  const option = picker.getByRole('option', { name, exact: true });
  await expect(option).toHaveCount(1);
  const viewId = (await option.getAttribute('value'))!;
  expect(viewId).toMatch(/^00B[A-Za-z0-9]{15}$/);
  await expect(picker).toHaveValue(viewId);
  const rows = page.getByRole('table', { name: 'Opportunities', exact: true }).locator('tbody tr');
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText(`${name} Z`);
  await expect(rows.nth(1)).toContainText(`${name} A`);
  // The owner shows by name, linked, never as an id.
  await expect(rows.nth(0)).not.toContainText(users.restricted.id);
  await expect(rows.nth(0).locator(`a[href$="/r/User/${users.restricted.id}"]`)).toBeVisible();
  await signOut(page);
  await expect(page).toHaveURL(/#\/signed-out/);
  await signIn(page, users.restricted, '#/o/Opportunity');
  await chooseLanguage(page, 'en_US');
  await expect(picker.getByRole('option', { name, exact: true })).toHaveCount(1);
  await picker.selectOption(viewId);
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText(`${name} Z`);
  await expect(rows.nth(1)).toContainText(`${name} A`);
  await expect(page.getByRole('button', { name: 'Edit view', exact: true })).toBeDisabled();
  await signOut(page);
  await expect(page).toHaveURL(/#\/signed-out/);
  await signIn(page, users.admin, '#/o/Opportunity');
  await picker.selectOption(viewId);
  await page.getByRole('button', { name: 'Edit view', exact: true }).click();
  const edit = page.getByRole('dialog', { name: 'Edit view', exact: true });
  await edit.getByRole('button', { name: 'Delete view', exact: true }).click();
  await edit.getByRole('group', { name: 'Delete this list view?', exact: true }).getByRole('button', { name: 'Delete view', exact: true }).click();
  await expect(edit).not.toBeVisible();
  await expect(picker.getByRole('option', { name, exact: true })).toHaveCount(0);
});

test('list view editor opens from its address over the list', async ({ page, users }) => {
  await signIn(page, users.admin, '#/o/Opportunity');
  await chooseLanguage(page, 'en_US');
  await page.goto('#/o/Opportunity?viewEditor=new');
  await page.reload();
  const editor = page.getByRole('dialog', { name: 'New view', exact: true });
  await expect(editor).toBeVisible();
  await expect(page.getByRole('table', { name: 'Opportunities', exact: true })).toBeAttached();
  await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(editor).not.toBeVisible();
  await expect(page).not.toHaveURL(/viewEditor/);
});

test('cancelling the list view editor returns focus to the toolbar button that opened it', async ({ page, users }) => {
  await signIn(page, users.admin, '#/o/Opportunity');
  await chooseLanguage(page, 'en_US');
  const create = page.getByRole('button', { name: 'New view', exact: true });
  await create.click();
  const editor = page.getByRole('dialog', { name: 'New view', exact: true });
  await expect(editor).toBeVisible();
  await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(editor).not.toBeVisible();
  await expect(page).not.toHaveURL(/viewEditor/);
  await expect(create).toBeFocused();
});
