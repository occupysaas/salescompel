import test from 'node:test';
import assert from 'node:assert/strict';
import { DashboardEditorState } from '../src/analytics/dashboard-state.ts';

const dashboard = { id: 'd1', developerName: 'D', label: 'D', description: '', folder: 'Private', canEdit: true, components: [{ type: 'Metric', reportId: 'r1', title: 'Total', measure: -1, sortDir: 'DESC' }] };
const request = async (path: string, method?: string) => {
  if (method === 'PATCH') return undefined;
  if (path === 'candidate/analytics/permissions') return { createCustomizeDashboards: true };
  if (path === 'candidate/reports') return [];
  return dashboard;
};

test('editor dirty follows edits and resets after a successful save', async () => {
  const s = new DashboardEditorState(request);
  const loading = s.load('d1'); assert.equal(s.dirty, false, 'not dirty before the first load completes');
  await loading; assert.equal(s.dirty, false);
  s.components[0]!.title = 'Changed'; assert.equal(s.dirty, true);
  s.components[0]!.reportId = 'r1';
  assert.equal(await s.save(), 'd1'); assert.equal(s.dirty, false);
  s.cancel();
});
