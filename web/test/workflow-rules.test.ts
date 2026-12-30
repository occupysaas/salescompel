// Mounted workflow Setup pages, route layers, and catalog contracts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRouter, createMemoryHistory } from 'vue-router';
import { startServer, mountSfc, type FakeElement } from './support/sfc-renderer.ts';

const page = '/setup/workflow-rules';
const base = 'candidate/workflowRules';
const rule = { id: 'R', name: 'Renewal', object: 'Lead', active: false, runs: true, missing: 1, missingTypes: ['Alert'] };
const detail = { ...rule, criteria: [], formula: 'true', actions: [
  { type: 'Task', name: 'Call', notificationNotSent: true, subject: 'Call today', assignedToType: 'owner', runs: true, dueDateOffset: 0 },
  { type: 'FieldUpdate', name: 'Call', runs: true, field: 'Description', operation: 'Literal', value: '', formula: 'unused' },
  { type: 'FieldUpdate', name: 'Computed', runs: true, field: 'Description', operation: 'Formula', formula: 'ABC' },
  { type: 'Task', name: 'Delegate', subject: 'Other', assignedToType: 'SalesTeam', runs: false },
  { type: 'Alert', name: 'Reminder', runs: false, code: 'email-not-sent', message: 'Email alert is not sent' },
], timeTriggers: [
  { id: 'early', offset: -7, unit: 'Days', field: 'Opportunity.CloseDate', actions: [] },
  { id: 'later', offset: 1, unit: 'Hours', field: '', actions: [] },
], report: { runs: true, reasons: [], missing: [{ action: 'Call', code: 'notification-not-sent' }] },
items: [{ id: 'P', recordId: 'ABC', state: 'failed', dueAt: '2026-12-19T12:00:00Z', error: 'Record locked' }] };
const errors = ['criteria-unsupported','formula-invalid','boolean-filter-invalid','time-trigger-invalid','value-invalid','assignee-unsupported','email-not-sent','outbound-not-sent','outbound-incomplete','outbound-field-unsupported','action-unsupported','action-missing','notification-not-sent','no-runnable-action','field-not-updateable'];
test('a reason repeats no generic server message and leaves no dangling dash', async ctx => {
  const server = await startServer(ctx);
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
  const { reasonText } = await server.ssrLoadModule('/src/setup/workflow-rule-state.ts');
  const plain = reasonText('field-not-updateable');
  assert.ok(plain);
  assert.equal(reasonText('field-not-updateable', 'Invalid target field for field update.'), plain);
  assert.equal(reasonText('value-invalid', 'An invalid option has been chosen.'), reasonText('value-invalid'));
  assert.equal(reasonText('assignee-unsupported', 'Unsupported task assignee: '), reasonText('assignee-unsupported'));
  assert.match(reasonText('assignee-unsupported', 'Unsupported task assignee: role'), / — role$/);
});
test('workflow checker findings have labels in each catalog', async () => {
  for (const locale of ['de','en_US','fr','iw','pt_BR']) {
    const messages = JSON.parse(await readFile(new URL('../../locales/messages/' + locale + '.json', import.meta.url), 'utf8'));
    for (const [group, keys] of Object.entries({
      trigger: ['onCreateOnly','onAllChanges','onCreateOrTriggeringUpdate'],
      kind: ['Alert','Task','FieldUpdate','OutboundMessage','KnowledgePublish','Send','FlowAction','FlowAutomation'],
      assignee: ['owner','creator','accountowner','accountcreator','user'],
      operation: ['Null','NextValue','PreviousValue','Literal','Formula','LookupValue'],
    })) for (const key of keys) assert.ok(messages['setup.workflow.' + group + '.' + key], locale + ' ' + key);
    assert.ok(messages['setup.workflow.homeHint']);
    const assignee = { de: /Zuständig/i, en_US: /assignee/i, fr: /destinataire/i, iw: /נמען/, pt_BR: /destinatário/i }[locale]!;
    for (const code of ['assignee-unsupported','notification-not-sent']) {
      assert.match(messages['setup.workflow.reason.' + code], assignee);
    }
    if (locale === 'fr') {
      assert.match(messages['setup.workflow.trigger.onCreateOrTriggeringUpdate'], /commence à satisfaire les critères/);
      assert.match(messages['setup.workflow.reason.boolean-filter-invalid'], /^Logique de filtre /);
    }
    if (locale === 'iw') {
      assert.match(messages['setup.workflow.noAccess'], /"שינוי כל הנתונים"/);
      assert.match(messages['setup.workflow.cannot'], /^לא יכול לפעול/);
      assert.match(messages['setup.workflow.reason.criteria-unsupported'], /קריטריונים/);
      assert.match(messages['setup.workflow.kind.FlowAutomation'], /תהליכים/);
      assert.equal(messages['setup.workflow.assignee.owner'], 'בעל הרשומה');
    }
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
  if (view === 'WorkflowRules') {
    i18n.global.setLocaleMessage('fr', JSON.parse(await readFile(new URL('../../locales/messages/fr.json', import.meta.url), 'utf8')));
    i18n.global.locale.value = 'fr';
  }
  const seen: string[] = [];
  let removed = false, running = true, active = true, denied = false;
  ctx.mock.method(globalThis, 'fetch', async (input: unknown, init?: RequestInit) => {
    const path = String(input).split('/v65.0/').at(-1)!;
    if (path.endsWith('/token')) return Response.json({ accessToken: 'token', expiresIn: 300, user: { locale: 'de_DE', timeZone: 'America/New_York' } });
    seen.push((init?.method ?? 'GET') + ' ' + path);
    if (denied) return Response.json([{errorCode:'INSUFFICIENT_ACCESS',message:'Denied'}], {status:403});
    if (path.endsWith('/deactivate')) { active = false; return Response.json({...detail, active}); }
    if (path.endsWith('/activate')) return Response.json({ errorCode: 'WORKFLOW_RULE_NOT_SUPPORTED', message: 'Refused', report: {
      runs: false, reasons: [{ code: 'formula-invalid', message: 'Unknown field X' }], missing: [] } }, { status: 409 });
    if (init?.method === 'DELETE') {
      if (running) return Response.json([{ errorCode: 'CONFLICT', message: "A running item can't be deleted. Try again when it finishes." }], { status: 409 });
      removed = true; return new Response(null, { status: 204 }); }
    if (path.endsWith('/R')) return Response.json({ ...detail, active, items: removed ? [] : detail.items });
    return Response.json([rule, { ...rule, id: 'B', name: 'Blocked', runs: false,
      firstReason: { action: '', code: 'no-runnable-action', message: 'No runnable workflow action' } },
      { ...rule, id: 'A', name: 'Account renewal', object: 'Account' }]);
  });
  await session.bootstrap(); ctx.after(() => session.endSession());
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push(page);
  const { root, focused } = await mountSfc('/src/setup/' + view + '.vue', { id: 'R', object: 'Lead' }, ctx, server, app => app.use(router));
  await settle();
  if (view === 'WorkflowRules') {
    assert.deepEqual(seen.filter(p => p.includes(base)), ['GET ' + base]);
    assert.ok(contents(root).includes(i18n.global.t('setup.workflow.partial.one', {count: 1, kinds: i18n.global.t('setup.workflow.kind.Alert')})));
    assert.ok(contents(root).includes(i18n.global.t('setup.workflow.reason.no-runnable-action')));
    assert.doesNotMatch(contents(root), /No runnable workflow action/);
    assert.doesNotMatch(contents(root), /Account renewal/);
    denied = true;
    root.find('select')[0]!.props.onChange({ target: { value: 'Lead' } });
    await settle(); assert.equal(router.currentRoute.value.fullPath, page + '?object=Lead');
    const failed = await mountSfc('/src/setup/WorkflowRules.vue', {object:'Lead'}, ctx, server, app => app.use(router));
    await settle();
    assert.ok(contents(failed.root).includes(i18n.global.t('setup.workflow.noAccess')));
    assert.equal(failed.root.find('p').find(p => p.props.role === 'alert')?.props.class, 'p-error');
    assert.doesNotMatch(contents(failed.root), /Renewal/);
  } else {
    assert.ok(seen.includes('GET ' + base + '/R'));
    assert.match(contents(root), /Call today/); assert.match(contents(root), /Record locked/);
    await ctx.test('field updates select the value by operation', () => {
      assert.match(contents(root), /Set Description to blank/);
      assert.match(contents(root), /Set Description to Formula — ABC/);
    });
    await ctx.test('unsupported assignee types retain their spelling', () => {
      assert.match(contents(root), /SalesTeam/);
    });
    await ctx.test('the notification note belongs only to the task sharing this name', () => {
      const notes = root.find('li').filter(li => contents(li).includes('assignee notification'));
      assert.equal(notes.length, 1);
      assert.match(contents(notes[0]!), /Call today/);
    });
    await ctx.test('the omitted alert shows one explanation', () => {
      assert.match(contents(root), /Email alert isn’t sent/);
      assert.doesNotMatch(contents(root), /Email alert is not sent/);
    });
    await ctx.test('the support state precedes criteria', () => {
      const text = contents(root);
      assert.ok(text.includes('Can run') && text.indexOf('Can run') < text.indexOf('Criteria'));
    });
    await root.find('button').find(b => b.text === 'Deactivate')!.props.onClick(); await settle();
    assert.ok(seen.includes('POST ' + base + '/R/deactivate'));
    await root.find('button').find(b => b.text === 'Activate')!.props.onClick(); await settle();
    assert.match(contents(root), /Invalid formula — Unknown field X/);
    assert.ok(contents(root).indexOf('Unknown field X') < contents(root).indexOf('Criteria'));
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

test('workflow list receives its query as a prop under a deep-linked detail', async () => {
  const { appRoutes } = await import('../src/app/routes.ts');
  const { fallbackLayers } = await import('../src/app/modal-layers.ts');
  const router = createRouter({history:createMemoryHistory(), routes:appRoutes({})});
  const list = router.resolve(page + '?object=Lead');
  const props = list.matched.at(-1)!.props.default;
  assert.deepEqual(typeof props === 'function' && props(list), {object:'Lead'});
  const detail = router.resolve(page + '/R?object=Lead');
  assert.deepEqual(detail.meta, {modal:'full',kind:'detail'});
  assert.deepEqual(detail.params, {id:'R'});
  assert.deepEqual(fallbackLayers(detail as never), {page:list.fullPath});
});
