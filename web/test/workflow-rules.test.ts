import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRouter, createMemoryHistory } from 'vue-router';
import { startServer, mountSfc, type FakeElement } from './support/sfc-renderer.ts';

const page = '/setup/workflow-rules';
const base = 'candidate/workflowRules';
const rule = { id: 'R', name: 'Renewal', object: 'Lead', active: false, runs: true, missing: 1 };
const detail = { ...rule, criteria: [], formula: 'true', actions: [
  { type: 'Task', name: 'Call', subject: 'Call today', assignedToType: 'owner', runs: true, dueDateOffset: 0 },
  { type: 'Alert', name: 'Reminder', runs: false, code: 'email-not-sent', message: 'Email alert is not sent' },
], timeTriggers: [
  { id: 'early', offset: -7, unit: 'Days', field: 'Opportunity.CloseDate', actions: [] },
  { id: 'later', offset: 1, unit: 'Hours', field: '', actions: [] },
], report: { runs: true, reasons: [], missing: [{ action: 'Call', code: 'notification-not-sent' }] },
items: [{ id: 'P', recordId: 'ABC', state: 'failed', dueAt: '2026-12-19T12:00:00Z', error: 'Record locked' }] };
const errors = ['criteria-unsupported','formula-invalid','boolean-filter-invalid','time-trigger-invalid','value-invalid','assignee-unsupported','email-not-sent','outbound-not-sent','action-unsupported','action-missing','notification-not-sent','no-runnable-action','field-not-updateable'];
test('workflow checker findings have labels in each catalog', async () => {
  for (const locale of ['de','en_US','fr','iw','pt_BR']) {
    const messages = JSON.parse(await readFile(new URL('../../locales/messages/' + locale + '.json', import.meta.url), 'utf8'));
    for (const code of errors) assert.ok(messages['setup.workflow.reason.' + code], locale + ' ' + code);
  }
});
const contents = (el: FakeElement): string => [el.text, ...el.children.map(contents)].join(' ');
const settle = async () => { for (let i = 0; i < 5; i++) await new Promise(resolve => setImmediate(resolve)); };
for (const view of ['WorkflowRules', 'WorkflowRuleDetail']) test(view + ' loads live workflow data and handles its controls', async ctx => {
  const server = await startServer(ctx);
  const session = await server.ssrLoadModule('/src/session.ts');
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
  const seen: string[] = [];
  let removed = false, running = true;
  ctx.mock.method(globalThis, 'fetch', async (input: unknown, init?: RequestInit) => {
    const path = String(input).split('/v65.0/').at(-1)!;
    if (path.endsWith('/token')) return Response.json({ accessToken: 'token', expiresIn: 300, user: { locale: 'de_DE', timeZone: 'America/New_York' } });
    seen.push((init?.method ?? 'GET') + ' ' + path);
    if (path.endsWith('/activate')) return Response.json({ errorCode: 'WORKFLOW_RULE_NOT_SUPPORTED', message: 'Refused', report: {
      runs: false, reasons: [{ code: 'formula-invalid', message: 'Unknown field X' }], missing: [] } }, { status: 409 });
    if (init?.method === 'DELETE') {
      if (running) return Response.json([{ errorCode: 'CONFLICT', message: "A running item can't be deleted. Try again when it finishes." }], { status: 409 });
      removed = true; return new Response(null, { status: 204 }); }
    return Response.json(path.endsWith('/R') ? { ...detail, items: removed ? [] : detail.items } : [rule]);
  });
  await session.bootstrap(); ctx.after(() => session.endSession());
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push(page);
  const { root, focused } = await mountSfc('/src/setup/' + view + '.vue', { id: 'R' }, ctx, server, app => app.use(router));
  await settle();
  if (view === 'WorkflowRules') {
    assert.ok(seen.includes('GET ' + base));
    assert.match(contents(root), /1 action isn’t run: email alert/);
    root.find('select')[0]!.props.onChange({ target: { value: 'Lead' } });
    await settle(); assert.equal(router.currentRoute.value.fullPath, page + '?object=Lead');
    assert.ok(seen.includes('GET ' + base + '?object=Lead'));
  } else {
    assert.ok(seen.includes('GET ' + base + '/R'));
    assert.match(contents(root), /Call today/); assert.match(contents(root), /Record locked/);
    await root.find('button').find(b => b.text === 'Activate')!.props.onClick(); await settle();
    assert.match(contents(root), /Unknown field X/);
    assert.ok(root.find('button').some(b => b.text === 'Activate'));
    assert.match(contents(root), /7 days before Close Date/);
    assert.match(contents(root), /1 hour after the rule runs/);
    assert.equal(root.find('time')[0]!.text, new Intl.DateTimeFormat('de-DE', {
      timeZone: 'America/New_York', dateStyle: 'medium', timeStyle: 'short',
    }).format(new Date(detail.items[0]!.dueAt)));
    const task = root.find('li').find(li => contents(li).includes('Call today'))!;
    assert.match(contents(task), /assignee notification isn’t sent/);
    assert.doesNotMatch(contents(task), /action isn’t run/);
    const opener = root.find('button').find(b => b.props['aria-label']?.includes('ABC'))!;
    opener.focus(); await opener.props.onClick(); await settle();
    const dialog = root.find('dialog').find(d => d.open && contents(d).includes('Cancel') && !contents(d).includes('Activate'))!;
    assert.equal(focused()?.text, 'Cancel');
    await dialog.find('button').find(b => b.text === 'Cancel')!.props.onClick(); await settle();
    assert.equal(focused(), opener); assert.equal(removed, false);
    await opener.props.onClick(); await settle();
    await dialog.find('button').find(b => b.text === 'Delete')!.props.onClick(); await settle();
    assert.equal(dialog.open, true); assert.match(contents(dialog), /running item can’t be deleted/);
    running = false;
    await dialog.find('button').find(b => b.text === 'Delete')!.props.onClick(); await settle();
    assert.equal(focused()?.text, 'Scheduled work');
    assert.ok(seen.includes('DELETE ' + base + '/R/items/P')); assert.doesNotMatch(contents(root), /Record locked/);
  }
});
