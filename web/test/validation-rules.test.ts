import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import { ApiError, type Field } from '../src/api.ts';
import { CHECK_DELAY, RuleEditorState, RuleListState, displayFields, errorLocation, formatProblem, usesPriorValue } from '../src/setup/rule-state.ts';
import { rulesApi, type Rule, type RulesApi } from '../src/setup/rules-api.ts';
import { checkSetupAccess, resetSetupAccess, setupAllowed } from '../src/setup/setup-access.ts';
import { navigation, liveNavigation, isCurrentNavigation } from '../src/app/navigation.ts';
import { fallbackLayers } from '../src/app/modal-layers.ts';

// A translation stand-in that shows the key and its values, so tests read the exact text.
const t = (key: string, values: Record<string, string | number> = {}) => {
  const english: Record<string, string> = { 'setup.problemAt': 'Line {line}, column {col}: {message}', 'setup.syntaxOk': 'Syntax OK', 'setup.topOfPage': 'Top of page' };
  return (english[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => String(values[name] ?? ''));
};
const fields: Field[] = [
  { name: 'CloseDate', label: 'Close Date', type: 'date', nillable: true, createable: true, updateable: true, length: 0 },
  { name: 'Amount', label: 'Amount', type: 'currency', nillable: true, createable: true, updateable: true, length: 0 },
  { name: 'CreatedDate', label: 'Created Date', type: 'datetime', nillable: false, createable: false, updateable: false, length: 0 },
];
const rule = (over: Partial<Rule> = {}): Rule => ({ object: 'Opportunity', name: 'Close_Date_Required', fullName: 'Opportunity.Close_Date_Required', active: true, description: 'Closed Won needs a close date', formula: 'ISBLANK(CloseDate)', errorMessage: 'Close Date is required', errorDisplayField: 'CloseDate', accepted: true, problem: '', modifiedBy: 'u1', modifiedAt: '2026-12-10T10:00:00Z', ...over });
function fakeApi(over: Partial<RulesApi> = {}): RulesApi & { calls: string[] } {
  const calls: string[] = [];
  return { calls,
    list: async () => [rule({ name: 'Zeta', fullName: 'Opportunity.Zeta', errorDisplayField: '' }), rule()],
    get: async () => rule(), create: async f => rule(f), update: async (_n, f) => rule(f), remove: async () => undefined,
    check: async (_o, formula) => { calls.push(`check:${formula}`); return { ok: true, problems: [] }; },
    test: async () => ({ total: 1204, failing: 3, records: [{ id: '006a', name: 'A' }] }),
    ...over };
}
function manualTimers() {
  let pending: (() => void) | null = null; let delay = 0;
  return { set: (run: () => void, ms: number) => { pending = run; delay = ms; return 1; }, clear: () => { pending = null; },
    fire: () => { const run = pending; pending = null; run?.(); }, get delay() { return delay; }, get pending() { return !!pending; } };
}
const describe = async () => ({ fields });

test('the client calls the planned endpoints', async () => {
  const seen: string[] = [];
  const api = rulesApi(async (path, method = 'GET') => { seen.push(`${method} ${path}`); return {}; });
  await api.list('Opportunity'); await api.get('Opportunity.R'); await api.create(rule()); await api.update('Opportunity.R', rule());
  await api.remove('Opportunity.R'); await api.check('Opportunity', 'x'); await api.test('Opportunity', 'x');
  assert.deepEqual(seen, ['GET candidate/validationRules?object=Opportunity', 'GET candidate/validationRules/Opportunity.R', 'POST candidate/validationRules',
    'PATCH candidate/validationRules/Opportunity.R', 'DELETE candidate/validationRules/Opportunity.R', 'POST candidate/validationRules/check', 'POST candidate/validationRules/test']);
});

test('the list shows name, active state, error location and modified date, sorted by name', async () => {
  const state = new RuleListState(t, fakeApi(), describe);
  await state.load('Opportunity');
  assert.deepEqual(state.rules.map(r => r.name), ['Close_Date_Required', 'Zeta']);
  assert.deepEqual(state.rules.map(r => state.location(r)), ['Close Date', 'Top of page']);
  assert.equal(errorLocation({ errorDisplayField: 'Gone__c' }, fields, t), 'Gone__c');
  assert.equal(state.rules[0]!.modifiedAt, '2026-12-10T10:00:00Z');
});

test('a list failure clears stale rows; 403 says Modify All Data is needed; delete removes the row', async () => {
  let fail = false;
  const state = new RuleListState(t, fakeApi({ list: async () => { if (fail) throw new ApiError(403, 'INSUFFICIENT_ACCESS'); return [rule()]; } }), describe);
  await state.load('Opportunity'); assert.equal(state.rules.length, 1);
  fail = true; await state.load('Opportunity', true);
  assert.deepEqual(state.rules, []); assert.equal(state.error, 'setup.noAccess');
  fail = false; await state.load('Opportunity');
  assert.equal(await state.remove('Opportunity.Close_Date_Required'), true); assert.deepEqual(state.rules, []);
});

test('the editor checks the syntax 400 ms after typing stops and shows Syntax OK or each problem at line and column', async () => {
  const timers = manualTimers();
  let answer = { ok: true, problems: [] as { message: string; line: number; col: number }[] };
  const api = fakeApi({ check: async (_o, formula) => { api.calls.push(formula); return answer; } });
  const state = new RuleEditorState(t, api, describe, timers);
  await state.load('Opportunity');
  state.form.formula = 'ISBLANK('; state.formulaChanged();
  state.form.formula = 'ISBLANK(Clo'; state.formulaChanged();
  assert.equal(timers.delay, CHECK_DELAY); assert.equal(CHECK_DELAY, 400);
  assert.deepEqual(api.calls, [], 'nothing is checked while typing');
  answer = { ok: false, problems: [{ message: 'Unknown field Clo', line: 1, col: 9 }] };
  timers.fire(); await new Promise(r => setImmediate(r));
  assert.deepEqual(api.calls, ['ISBLANK(Clo'], 'only the last text is checked');
  assert.deepEqual(state.checkMessages(), ['Line 1, column 9: Unknown field Clo']);
  answer = { ok: true, problems: [] };
  state.form.formula = 'ISBLANK(CloseDate)'; state.formulaChanged(); timers.fire(); await new Promise(r => setImmediate(r));
  assert.deepEqual(state.checkMessages(), ['Syntax OK']);
  state.form.formula = ''; state.formulaChanged();
  assert.equal(timers.pending, false); assert.deepEqual(state.checkMessages(), []);
});

test('the display-field picker lists the object’s editable fields by label, with Top of page as the other choice', async () => {
  const state = new RuleEditorState(t, fakeApi(), describe, manualTimers());
  await state.load('Opportunity', 'Opportunity.Close_Date_Required');
  assert.deepEqual(state.choices.map(f => f.label), ['Amount', 'Close Date']);
  assert.equal(state.location, 'field');
  state.location = 'top';
  assert.equal(state.payload().errorDisplayField, '', 'Top of page sends no field');
  assert.deepEqual(displayFields(fields, 'Missing__c').map(f => f.name), ['Amount', 'CloseDate', 'Missing__c']);
});

test('Test against records shows Would reject N of M with up to 20 links; ISCHANGED and PRIORVALUE disable it', async () => {
  const records = Array.from({ length: 25 }, (_, i) => ({ id: `006${i}`, name: `Opp ${i}` }));
  const state = new RuleEditorState(t, fakeApi({ test: async () => ({ total: 1204, failing: 25, records }) }), describe, manualTimers());
  await state.load('Opportunity');
  state.form.formula = 'ISBLANK(CloseDate)'; state.formulaChanged();
  await state.test();
  assert.equal(state.testResult?.failing, 25); assert.equal(state.testResult?.total, 1204);
  assert.equal(state.testResult?.records.length, 20);
  state.form.formula = 'ISCHANGED(StageName)'; state.formulaChanged();
  assert.equal(state.testResult, null, 'editing the formula drops the old result');
  assert.equal(state.testBlocked, true);
  for (const formula of ['priorvalue (Amount) > 0', 'AND(true, ISCHANGED(CloseDate))']) assert.equal(usesPriorValue(formula), true, formula);
  for (const formula of ['"ISCHANGED(x)" = Name', '/* PRIORVALUE(Amount) */ true', 'MY_ISCHANGED_FLAG__c']) assert.equal(usesPriorValue(formula), false, formula);
});

test('a test timeout says so', async () => {
  const state = new RuleEditorState(t, fakeApi({ test: async () => { throw new ApiError(503, 'REQUEST_RUNNING_TOO_LONG'); } }), describe, manualTimers());
  await state.load('Opportunity'); state.form.formula = 'true';
  await state.test(); assert.equal(state.testError, 'setup.testTimeout');
});

test('a refusal for volume stays its code for RequestError and the modal; only the test\'s own 503 is a timeout', async () => {
  const throttled = new ApiError(429, 'REQUEST_LIMIT_EXCEEDED'); throttled.retryAfter = 12;
  const daily = new ApiError(403, 'REQUEST_LIMIT_EXCEEDED');
  const list = new RuleListState(t, fakeApi({ list: async () => { throw daily; }, remove: async () => { throw throttled; } }), describe);
  await list.load('Opportunity'); assert.equal(list.error, 'REQUEST_LIMIT_EXCEEDED');
  assert.equal(await list.remove('Opportunity.Zeta'), false); assert.equal(list.deleteError, 'REQUEST_LIMIT_EXCEEDED:12');
  const failing = new RuleEditorState(t, fakeApi({ get: async () => { throw throttled; } }), describe, manualTimers());
  await failing.load('Opportunity', 'Opportunity.Zeta'); assert.equal(failing.loadError, 'REQUEST_LIMIT_EXCEEDED:12');
  const state = new RuleEditorState(t, fakeApi({ create: async () => { throw throttled; }, test: async () => { throw new ApiError(503, 'SERVER_UNAVAILABLE'); } }), describe, manualTimers());
  await state.load('Opportunity'); Object.assign(state.form, { name: 'R', formula: 'true', errorMessage: 'Bad' });
  assert.equal(await state.save(), null); assert.equal(state.saveError, 'REQUEST_LIMIT_EXCEEDED:12');
  await state.test(); assert.equal(state.testError, 'error.SERVER_UNAVAILABLE'); // Plan 59: a known code is its sentence
  for (const file of ['ValidationRules.vue', 'ValidationRuleEditor.vue']) {
    const source = await readFile(new URL(`../src/setup/${file}`, import.meta.url), 'utf8');
    assert.equal(source.match(/<RequestError :code="state\.\w+" bare \/>/g)?.length, file === 'ValidationRules.vue' ? 1 : 2, file);
  }
});
test('save errors show inline with their problems, and the editor stays dirty', async () => {
  const error = new ApiError(400, 'INVALID_FORMULA'); error.message = 'Unknown field Foo'; error.problems = [{ message: 'Unknown field Foo', line: 2, col: 3 }];
  const state = new RuleEditorState(t, fakeApi({ create: async () => { throw error; } }), describe, manualTimers());
  await state.load('Opportunity');
  Object.assign(state.form, { name: 'R', formula: 'Foo', errorMessage: 'Bad' });
  assert.equal(await state.save(), null);
  assert.equal(state.saveError, 'Unknown field Foo');
  assert.deepEqual(state.saveProblemMessages(), ['Line 2, column 3: Unknown field Foo']);
  assert.equal(state.dirty, true);
  const duplicate = new ApiError(400, 'DUPLICATE_VALUE'); duplicate.message = 'A validation rule with this name already exists';
  const second = new RuleEditorState(t, fakeApi({ create: async () => { throw duplicate; } }), describe, manualTimers());
  await second.load('Opportunity'); Object.assign(second.form, { name: 'R', formula: 'true', errorMessage: 'x' });
  await second.save(); assert.equal(second.saveError, 'A validation rule with this name already exists');
});

test('the editor is dirty only after an edit, and clean after a successful save', async () => {
  const state = new RuleEditorState(t, fakeApi(), describe, manualTimers());
  const loading = state.load('Opportunity', 'Opportunity.Close_Date_Required');
  assert.equal(state.dirty, false); await loading; assert.equal(state.dirty, false);
  state.form.errorMessage = 'Changed'; assert.equal(state.dirty, true);
  assert.ok(await state.save()); assert.equal(state.dirty, false);
});

test('a message with markup stays plain text, and no setup component uses v-html', async () => {
  const markup = '<b>Close</b> & date';
  assert.equal(formatProblem({ message: markup, line: 1, col: 2 }, t), `Line 1, column 2: ${markup}`);
  const dir = new URL('../src/setup/', import.meta.url);
  for (const file of (await readdir(dir)).filter(f => f.endsWith('.vue'))) {
    assert.doesNotMatch(await readFile(new URL(file, dir), 'utf8'), /v-html|innerHTML/, file);
  }
});

test('the Setup entry shows only when the rules endpoint answers, cached for the session', async () => {
  resetSetupAccess();
  let calls = 0;
  assert.equal(await checkSetupAccess(async () => { calls++; throw new ApiError(403, 'INSUFFICIENT_ACCESS'); }), false);
  assert.equal(await checkSetupAccess(async () => { calls++; return []; }), false, 'cached until the next load');
  assert.equal(calls, 1); assert.equal(setupAllowed.value, false);
  resetSetupAccess();
  assert.equal(await checkSetupAccess(async path => { assert.equal(path, 'candidate/validationRules?object=Account'); return []; }), true);
  assert.equal(setupAllowed.value, true);
  const item = liveNavigation(navigation, [], true).find(i => i.key === 'settings')!.children!.find(i => i.key === 'setup')!;
  assert.equal(item.path, '/setup');
  assert.equal(isCurrentNavigation(item, '/setup/objects/Account/validation-rules'), true);
  assert.equal(isCurrentNavigation(item, '/o/Account'), false);
  resetSetupAccess();
});

test('a rule editor opened directly closes to its object’s rules list', () => {
  const route = { path: '/setup/objects/Opportunity/validation-rules/new', fullPath: '/setup/objects/Opportunity/validation-rules/new', params: { object: 'Opportunity' }, query: {}, meta: { modal: 'full' as const, kind: 'form' as const } };
  assert.deepEqual(fallbackLayers(route), { page: '/setup/objects/Opportunity/validation-rules' });
});

test('the editor asks before discarding unsaved edits from the X', async t => {
  const Vue = await import('vue');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const { RuleEditorState: State } = await server.ssrLoadModule('/src/setup/rule-state.ts');
  const state = new State((key: string) => key, fakeApi(), describe, manualTimers());
  await state.load('Opportunity', 'Opportunity.Close_Date_Required');
  state.form.errorMessage = 'Changed';
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push('/setup/objects/Opportunity/validation-rules/Close_Date_Required/edit');
  const { root } = await mountSfc('/src/setup/ValidationRuleEditor.vue', { object: 'Opportunity', name: 'Close_Date_Required', state }, t, server, app => { app.use(router); });
  await Vue.nextTick();
  const dialogs = root.find('dialog');
  const x = dialogs[0]!.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  x.props.onClick(); await Vue.nextTick();
  assert.equal(dialogs.at(-1)!.open, true, 'the discard confirmation opens');
  assert.equal(dialogs[0]!.open, true, 'the editor stays open');
  // The picker lists the fields, and Top of page is a choice.
  const options = root.find('option').map(o => o.text || o.children.map(c => c.text).join(''));
  assert.ok(options.includes('Close Date') && options.includes('Amount'));
  assert.ok(root.find('label').some(l => (l.text || l.children.map(c => c.text).join('')) === 'setup.topOfPage'));
});

test('setup addresses canonicalize the object name in its own segment', async () => {
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const { appRoutes } = await import('../src/app/routes.ts');
  const { createSessionGuard } = await import('../src/app/route-guard.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const guard = createSessionGuard({ bootstrap: async () => ({ id: 'u', name: 'U', username: 'u', language: 'en_US', locale: 'en_US', timeZone: 'UTC' }), loadObjects: async () => [{ name: 'Opportunity', queryable: true }], applyLanguage: async () => {} });
  router.beforeEach(guard.beforeEach);
  await router.push('/setup/objects/opportunity/validation-rules/R1/edit');
  assert.equal(router.currentRoute.value.path, '/setup/objects/Opportunity/validation-rules/R1/edit');
  await router.push('/setup');
  assert.equal(router.currentRoute.value.path, '/setup');
});

test('editing the formula clears the old syntax answer at once', async () => {
  const timers = manualTimers();
  const state = new RuleEditorState(t, fakeApi(), describe, timers);
  await state.load('Opportunity');
  state.form.formula = 'true'; state.formulaChanged(); timers.fire(); await new Promise(r => setImmediate(r));
  assert.deepEqual(state.checkMessages(), ['Syntax OK']);
  state.form.formula = 'true &&'; state.formulaChanged();
  assert.equal(state.checkStatus, 'checking'); assert.deepEqual(state.checkProblems, []);
  assert.notDeepEqual(state.checkMessages(), ['Syntax OK']);
});

test('a comment marker inside a string does not hide ISCHANGED', () => {
  assert.equal(usesPriorValue('"a/*b" & ISCHANGED(X)'), true);
  assert.equal(usesPriorValue("'*/' & /* \"ISCHANGED(X)\" */ true"), false);
});

test('a stale check answer arriving after a newer edit is dropped', async () => {
  const timers = manualTimers();
  const answers: ((r: { ok: boolean; problems: { message: string; line: number; col: number }[] }) => void)[] = [];
  const state = new RuleEditorState(t, fakeApi({ check: () => new Promise(resolve => { answers.push(resolve); }) }), describe, timers);
  await state.load('Opportunity');
  state.form.formula = 'Bad('; state.formulaChanged(); timers.fire();
  state.form.formula = 'true'; state.formulaChanged(); timers.fire();
  answers[1]!({ ok: true, problems: [] }); await new Promise(r => setImmediate(r));
  answers[0]!({ ok: false, problems: [{ message: 'Old', line: 1, col: 1 }] }); await new Promise(r => setImmediate(r));
  assert.deepEqual(state.checkMessages(), ['Syntax OK']);
});

test('renaming a rule updates it through its old full name', async () => {
  const seen: [string, string][] = [];
  const state = new RuleEditorState(t, fakeApi({ update: async (fullName, f) => { seen.push([fullName, f.name]); return rule(f); } }), describe, manualTimers());
  await state.load('Opportunity', 'Opportunity.Close_Date_Required');
  state.form.name = 'Close_Date_Needed';
  assert.ok(await state.save());
  assert.deepEqual(seen, [['Opportunity.Close_Date_Required', 'Close_Date_Needed']]);
});

test('a test refused with an array error shows the server message', async () => {
  const error = new ApiError(400, 'INVALID_FIELD'); error.message = 'ISCHANGED and PRIORVALUE require a prior record';
  const state = new RuleEditorState(t, fakeApi({ test: async () => { throw error; } }), describe, manualTimers());
  await state.load('Opportunity'); state.form.formula = 'true';
  await state.test();
  assert.equal(state.testError, 'ISCHANGED and PRIORVALUE require a prior record');
  assert.deepEqual(state.testProblemMessages(), []);
  const formula = new ApiError(400, 'INVALID_FORMULA'); formula.message = 'A'; formula.problems = [{ message: 'A', line: 1, col: 2 }, { message: 'B', line: 3, col: 4 }];
  const second = new RuleEditorState(t, fakeApi({ test: async () => { throw formula; } }), describe, manualTimers());
  await second.load('Opportunity'); second.form.formula = 'x';
  await second.test();
  assert.deepEqual(second.testProblemMessages(), ['Line 1, column 2: A', 'Line 3, column 4: B']);
});

test('delete asks in a confirmation that focuses Cancel, and closes after deleting', async t => {
  const Vue = await import('vue');
  const { createRouter, createMemoryHistory } = await import('vue-router');
  const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const { RuleListState: State } = await server.ssrLoadModule('/src/setup/rule-state.ts');
  const removed: string[] = [];
  const state = new State((key: string) => key, fakeApi({ remove: async (name: string) => { removed.push(name); } }), describe);
  await state.load('Opportunity');
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push('/setup/objects/Opportunity/validation-rules');
  const { root, focused } = await mountSfc('/src/setup/ValidationRules.vue', { object: 'Opportunity', state }, t, server, app => { app.use(router); });
  await Vue.nextTick();
  const dialog = root.find('dialog')[0]!;
  const text = (el: { text: string; children: { text: string }[] }) => el.text || el.children.map(c => c.text).join('');
  const rowDelete = root.find('button').find(b => b.props['aria-label'] === 'setup.deleteNamed')!;
  rowDelete.props.onClick(); await Vue.nextTick();
  assert.equal(dialog.open, true);
  const [cancel, confirm] = dialog.find('footer')[0]!.find('button');
  assert.equal(focused(), cancel, 'the safe choice has focus');
  assert.equal(text(confirm!), 'setup.delete');
  await confirm!.props.onClick(); await new Promise(r => setImmediate(r)); await Vue.nextTick();
  assert.deepEqual(removed, ['Opportunity.Close_Date_Required']);
  assert.equal(dialog.open, false);
  assert.deepEqual(state.rules.map((r: Rule) => r.name), ['Zeta']);
});
