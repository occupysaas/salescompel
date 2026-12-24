import { expect } from '@playwright/test';
import { test, signIn, api, owner, candidateTenant } from './helpers/app-session';
import { createBrowserFixture } from './helpers/candidate-fixtures';
import { reportsCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import type { Result, DashboardRun } from '../src/analytics/api.ts';

test('report builder and dashboard journey', async ({ page, request, users }) => {
  const run = process.env.CANDIDATE_RUN_ID!;
  const name = `p43browser${run}`;
  const resources: string[] = [];
  const setDefault = async (object: string, access: string) => owner([
    'sharing', 'set-default', '--tenant', candidateTenant(), '--object', object, '--access', access,
  ]);
  try {
    await setDefault('Account', 'None');
    await setDefault('Opportunity', 'None');
    for (const [tag, ownerId, stage, amount] of [
      ['admin', users.admin.id, 'Qualify', '200.20'],
      ['restricted', users.restricted.id, 'Propose', '100.10'],
    ]) {
      await createBrowserFixture(request, 'Opportunity', {
        Name: `${name} ${tag}`, OwnerId: ownerId!, StageName: stage!, Amount: amount!, CloseDate: '2026-12-31',
      });
    }
    await signIn(page, users.admin, '#/analytics/reports/new');
    await page.locator('.p-preferences select').first().selectOption('en_US');
    const builder = page.getByRole('dialog', { name: 'Report builder' });
    await expect(builder).toBeVisible();
    await expect(page.locator('main h1')).toHaveText('Reports');
    const fields = page.waitForResponse(r => r.url().includes('/candidate/reports/fields?object=Opportunity') && r.request().method() === 'GET');
    await builder.getByLabel('Object', { exact: true }).selectOption({ value: 'Opportunity' });
    expect((await fields).ok()).toBe(true);
    await builder.getByLabel('Name', { exact: true }).fill(name);
    await builder.getByLabel('API name', { exact: true }).fill(`P43_B_${run}`);
    await builder.getByLabel('Folder', { exact: true }).selectOption('Public');
    await builder.getByLabel('Format', { exact: true }).selectOption('Summary');
    await builder.getByLabel('Grouping', { exact: true }).selectOption({ value: 'StageName' });
    await builder.getByRole('button', { name: 'Add grouping', exact: true }).click();
    await builder.getByLabel('Measure', { exact: true }).selectOption({ value: 'Amount' });
    await builder.getByRole('button', { name: 'Add measure', exact: true }).click();
    await builder.getByLabel('Function', { exact: true }).selectOption('SUM');
    await builder.getByLabel('Filter', { exact: true }).selectOption({ value: 'Name' });
    await builder.getByRole('button', { name: 'Add filter', exact: true }).click();
    const filter = builder.getByRole('group', { name: 'Filter 1', exact: true });
    await filter.getByLabel('Operator', { exact: true }).selectOption('startsWith');
    await filter.getByLabel('Value', { exact: true }).fill(name);
    const savedReport = page.waitForResponse(r => r.url().endsWith('/candidate/reports') && r.request().method() === 'POST');
    const reportRun = page.waitForResponse(r => /\/candidate\/reports\/[^/]+\/run$/.test(r.url()) && r.request().method() === 'POST');
    await builder.getByRole('button', { name: 'Save', exact: true }).click();
    const saved = await savedReport;
    expect(saved.status()).toBe(201);
    const reportId = (await saved.json()).id as string;
    resources.push(`candidate/reports/${reportId}`);
    const reportResponse = await reportRun;
    expect(reportResponse.ok()).toBe(true);
    const result = await reportResponse.json() as Result;
    expect(result.total).toEqual({ count: 2, measures: ['300.3'] });
    await expect(page.locator('main h1')).toHaveText(name);
    await expect(page.locator('tfoot')).toContainText('300.30');
    await expect(page.locator('tfoot td').first()).toHaveText('2');

    const reports = page.waitForResponse(r => r.url().endsWith('/candidate/reports') && r.request().method() === 'GET');
    await page.goto('/#/analytics/dashboards/new');
    expect((await reports).ok()).toBe(true);
    const editor = page.getByRole('dialog', { name: 'Dashboard editor' });
    await expect(editor).toBeVisible();
    // Changing only the hash keeps the document, so the builder opens over the page it came
    // from (the report just saved), not over the Dashboards fallback of a fresh load.
    await expect(page.locator('main h1')).toHaveText(name);
    await editor.getByLabel('Name', { exact: true }).fill(`${name} dashboard`);
    await editor.getByLabel('API name', { exact: true }).fill(`P43_DB_${run}`);
    await editor.getByLabel('Folder', { exact: true }).selectOption('Public');
    const bar = editor.getByRole('group', { name: 'Component 1', exact: true });
    await bar.getByLabel('Component type', { exact: true }).selectOption('BarChart');
    await bar.getByLabel('Report', { exact: true }).selectOption(reportId);
    await bar.getByLabel('Measure', { exact: true }).selectOption('0');
    await editor.getByRole('button', { name: 'Add component', exact: true }).click();
    const metric = editor.getByRole('group', { name: 'Component 2', exact: true });
    await metric.getByLabel('Component type', { exact: true }).selectOption('Metric');
    await metric.getByLabel('Report', { exact: true }).selectOption(reportId);
    await metric.getByLabel('Measure', { exact: true }).selectOption('0');
    const savedDashboard = page.waitForResponse(r => r.url().endsWith('/candidate/dashboards') && r.request().method() === 'POST');
    const dashboardRun = page.waitForResponse(r => /\/candidate\/dashboards\/[^/]+\/run$/.test(r.url()) && r.request().method() === 'POST');
    await editor.getByRole('button', { name: 'Save', exact: true }).click();
    const dashboardResponse = await savedDashboard;
    expect(dashboardResponse.status()).toBe(201);
    const dashboardId = (await dashboardResponse.json()).id as string;
    resources.push(`candidate/dashboards/${dashboardId}`);
    const adminResponse = await dashboardRun;
    expect(adminResponse.ok()).toBe(true);
    const admin = await adminResponse.json() as DashboardRun;
    expect(admin.components[1]).toMatchObject({ status: 'ok', value: '300.3' });
    await expect(page.locator('.metric')).toContainText('300.30');
    await expect(page.getByRole('img', { name: /^Bar chart:/ })).toHaveAccessibleName(/Qualify.*200\.20/);
    await page.locator('.p-sidebar-bottom button').click();
    await expect(page).toHaveURL(/#\/signed-out/);
    const secondRun = page.waitForResponse(r => r.url().endsWith(`/candidate/dashboards/${dashboardId}/run`) && r.request().method() === 'POST');
    await signIn(page, users.restricted, `#/analytics/dashboards/${dashboardId}`);
    const viewerResponse = await secondRun;
    expect(viewerResponse.ok()).toBe(true);
    const viewer = await viewerResponse.json() as DashboardRun;
    expect(viewer.components[1]).toMatchObject({ status: 'ok', value: '100.1' });
    expect(viewer.components[0]!.rows).toEqual([{ label: 'Propose', value: '100.1' }]);
    await expect(page.locator('.metric')).toContainText('100.10');
    await expect(page.getByRole('img', { name: /^Bar chart:/ })).toHaveAccessibleName(/Propose.*100\.10/);
    await expect(page.getByRole('img', { name: /^Bar chart:/ })).not.toHaveAccessibleName(/Qualify/);
    await expect(page.getByRole('link', { name: 'Edit', exact: true })).toHaveCount(0);
  } finally {
    await reportsCleanup([
      ['resources', () => reportsCleanup(resources.reverse().map(path => ['resources', () => api(request, path, 'DELETE')]))],
      ['opportunity-default', () => setDefault('Opportunity', 'Edit')],
      ['account-default', () => setDefault('Account', 'Edit')],
    ]);
  }
});
