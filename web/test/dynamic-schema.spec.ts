import { writeFileSync } from 'node:fs';
import { expect } from '@playwright/test';
import { test, signIn, save, api, owner, candidateTenant } from './helpers/app-session';
import { signOut } from './helpers/header';

test('connected/dynamic-schema', async ({ page, users }) => {
  const object = process.env.CANDIDATE_CUSTOM_OBJECT!;
  await signIn(page, users.admin, `#/o/${object}`);
  await page.locator('main .p-title > a').click();
  const name = `Schema browser ${process.env.CANDIDATE_RUN_ID}`;
  await page.getByLabel('Name', { exact: true }).fill(name);
  await page.getByLabel('Notes', { exact: true }).fill('Browser custom value');
  await page.getByLabel('Project key', { exact: true }).fill('  UI key  ');
  await expect(page.getByLabel('<img src=x onerror=alert(1)>', { exact: true })).toBeVisible();
  await expect(page.locator('img[src=x]')).toHaveCount(0);
  await save(page);
  await expect(page.locator('main')).toContainText('Browser custom value');
  await page.getByRole('dialog', { name, exact: true }).getByRole('link', { name: 'Edit', exact: true }).click();
  await expect(page.getByLabel('Project key', { exact: true })).toHaveValue('  UI key  ');
  await expect(page.getByLabel('Notes', { exact: true })).toHaveValue('Browser custom value');
});
test('connected/dynamic-isolation', async ({ page, users }) => {
  await signIn(page, users.admin, '#/settings');
  await expect(page.getByRole('link', { name: 'Projects', exact: true }).first()).toBeVisible();
  await signOut(page);
  await signIn(page, users.other, '#/settings');
  await expect(page.getByRole('link', { name: 'Projects', exact: true })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Other projects', exact: true }).first()).toBeVisible();
});
test('connected/dynamic-stale-response', async ({ page, users }) => {
  await signIn(page, users.admin, '#/settings');
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  await page.route('**/sobjects/*/describe', async route => { await held; await route.continue().catch(() => {}); });
  await page.locator('main a[href="#/o/Account"]').click();
  await signOut(page);
  release();
  await expect(page).toHaveURL(/#\/signed-out/);
  await expect(page.locator('table, form')).toHaveCount(0);
});

// Grant only object read: Name follows object access; Notes remains hidden by FLS.
test('connected/dynamic-restricted', async ({ page, request, users }) => {
  const object = process.env.CANDIDATE_CUSTOM_OBJECT!;
  const name = `P36_Browser_${process.env.CANDIDATE_RUN_ID}`;
  const { id: permissionSet } = await api(request, 'sobjects/PermissionSet', 'POST', { Name: name, Label: name });
  const description = await api(request, `sobjects/${object}/describe`);
  const layoutName = `${description.label} Layout`;
  const layoutFile = test.info().outputPath('restricted-layout.json');
  writeFileSync(layoutFile, JSON.stringify({ version: 1, detailSections: [
    { heading: 'Restricted fields', useHeading: true, columns: 2, rows: [['Name', 'Notes__c']] },
  ], editSections: [], relatedLists: [] }));
  const layoutArgs = ['--tenant', candidateTenant(), '--object', object, '--name', layoutName];
  let assignment: string | undefined;
  let layoutCreated = false;
  let savedView: { id: string; columns: string[] } | undefined;
  try {
    await api(request, 'sobjects/ObjectPermissions', 'POST', {
      ParentId: permissionSet, SobjectType: object, PermissionsRead: true, PermissionsViewAllRecords: true,
    });
    assignment = (await api(request, 'sobjects/PermissionSetAssignment', 'POST', {
      AssigneeId: users.restricted.id, PermissionSetId: permissionSet,
    })).id;
    owner(['layout', 'set', ...layoutArgs, '--file', layoutFile]);
    layoutCreated = true;
    // Saved list columns are independent of the detail layout in Plan 42.
    // Include the hidden field deliberately to prove it is masked for the caller.
    const views = await api(request, `candidate/sobjects/${object}/listviews`);
    savedView = views.listviews.find((view: { builtin: string }) => view.builtin === 'All');
    expect(savedView).toBeTruthy();
    await api(request, `candidate/sobjects/${object}/listviews/${savedView!.id}`, 'PATCH', { columns: ['Name', 'Notes__c'] });
    await signIn(page, users.restricted, `#/o/${object}`);
    await expect(page.getByRole('columnheader', { name: 'Name', exact: true })).toBeVisible();
    await expect(page.getByRole('columnheader')).toHaveCount(1);
    await expect(page.getByRole('columnheader')).toHaveText(['Name']);
    await expect(page.locator('main')).not.toContainText('Browser custom value');
  } finally {
    if (savedView) await api(request, `candidate/sobjects/${object}/listviews/${savedView.id}`, 'PATCH', { columns: savedView.columns });
    if (layoutCreated) owner(['layout', 'delete', ...layoutArgs]);
    if (assignment) await api(request, `sobjects/PermissionSetAssignment/${assignment}`, 'DELETE');
    await api(request, `sobjects/PermissionSet/${permissionSet}`, 'DELETE');
  }
});
