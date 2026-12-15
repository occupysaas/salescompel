import test from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from '../src/api.ts';
import { CHECK_DELAY } from '../src/setup/rule-state.ts';
import { FieldEditorState, FieldListState, fieldStatus, isNumeric, validFieldName } from '../src/setup/field-state.ts';
import { fieldsApi, type FieldsApi, type FormulaField, type FormulaFieldProps } from '../src/setup/fields-api.ts';
import { fallbackLayers } from '../src/app/modal-layers.ts';

// A translation stand-in that shows the key and its values, so tests read the exact text.
const t = (key: string, values: Record<string, string | number> = {}) => {
  const english: Record<string, string> = { 'setup.problemAt': 'Line {line}, column {col}: {message}', 'setup.syntaxOk': 'Syntax OK', 'setup.calculated': 'Calculated', 'setup.notCalculated': 'Not calculated: {reason}' };
  return (english[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => String(values[name] ?? ''));
};
const field = (over: Partial<FormulaField> = {}): FormulaField => ({ object: 'Opportunity', name: 'Days_Open__c', fullName: 'Opportunity.Days_Open__c', label: 'Days open', formula: 'TODAY() - DATEVALUE(CreatedDate)', returnType: 'Number', precision: 18, scale: 0, blankAsZero: true, calculated: true, reason: '', ...over });
function fakeApi(over: Partial<FieldsApi> = {}): FieldsApi & { calls: string[] } {
  const calls: string[] = [];
  return { calls,
    list: async () => [field({ name: 'Zeta__c', fullName: 'Opportunity.Zeta__c', label: 'Zeta' }), field()],
    get: async () => field(), create: async p => field(p), update: async (_n, p) => field(p), remove: async () => undefined,
    check: async p => { calls.push(`check:${p.returnType}:${p.formula}`); return { ok: true, problems: [] }; },
    ...over };
}
function manualTimers() {
  let pending: (() => void) | null = null; let delay = 0;
  return { set: (run: () => void, ms: number) => { pending = run; delay = ms; return 1; }, clear: () => { pending = null; },
    fire: () => { const run = pending; pending = null; run?.(); }, get delay() { return delay; }, get pending() { return !!pending; } };
}
const describe = async () => ({ fields: [], label: 'Opportunity' });
const settle = () => new Promise(resolve => setImmediate(resolve));

test('the client calls the formula field endpoints', async () => {
  const seen: string[] = [];
  const api = fieldsApi(async (path, method = 'GET') => { seen.push(`${method} ${path}`); return {}; });
  const props: FormulaFieldProps = field();
  await api.list('Opportunity'); await api.get('Opportunity.Days_Open__c'); await api.create(props);
  await api.update('Opportunity.Days_Open__c', props); await api.remove('Opportunity.Days_Open__c'); await api.check(props);
  assert.deepEqual(seen, ['GET candidate/formulaFields?object=Opportunity', 'GET candidate/formulaFields/Opportunity.Days_Open__c', 'POST candidate/formulaFields',
    'PATCH candidate/formulaFields/Opportunity.Days_Open__c', 'DELETE candidate/formulaFields/Opportunity.Days_Open__c', 'POST candidate/formulaFields/check']);
});

test('names, numeric types and the status text', () => {
  for (const name of ['Days_Open__c', 'A__c', 'a1_b2__c']) assert.equal(validFieldName(name), true, name);
  for (const name of ['', 'Days_Open', '1Day__c', 'Days__Open__c', 'Days Open__c', '_Days__c', 'Days___c']) assert.equal(validFieldName(name), false, name);
  assert.equal(isNumeric('Percent'), true);
  assert.equal(isNumeric('Checkbox'), false);
  assert.equal(fieldStatus(field(), t), 'Calculated');
  assert.equal(fieldStatus(field({ calculated: false, reason: 'Function TIMENOW is not supported yet' }), t), 'Not calculated: Function TIMENOW is not supported yet');
});

test('the list sorts by label, keeps rows on a refresh and removes a deleted field', async () => {
  const state = new FieldListState(t, fakeApi(), describe);
  await state.load('Opportunity');
  assert.deepEqual(state.fields.map(f => f.label), ['Days open', 'Zeta']);
  assert.equal(state.label, 'Opportunity');
  const refresh = state.load('Opportunity', true);
  assert.equal(state.fields.length, 2);
  await refresh;
  assert.equal(await state.remove('Opportunity.Zeta__c'), true);
  assert.deepEqual(state.fields.map(f => f.name), ['Days_Open__c']);
});

test('a refused delete shows the server reason and keeps the row', async () => {
  const api = fakeApi({ remove: async () => { const refused = new ApiError(400, 'FIELD_INTEGRITY_EXCEPTION'); refused.message = 'This custom field is referenced elsewhere in salesforce.com. : Validation Rule - Short.'; throw refused; } });
  const state = new FieldListState(t, api, describe);
  await state.load('Opportunity');
  assert.equal(await state.remove('Opportunity.Zeta__c'), false);
  assert.equal(state.fields.length, 2);
  assert.match(state.deleteError, /Validation Rule - Short/);
});

test('a list that fails to load shows the error and no rows', async () => {
  const state = new FieldListState(t, fakeApi({ list: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS'); } }), describe);
  await state.load('Opportunity');
  assert.equal(state.error, 'setup.noAccess');
  assert.deepEqual(state.fields, []);
});

test('a new field starts as a number, sends sizes only for numbers and needs a valid name', async () => {
  const state = new FieldEditorState(t, fakeApi(), manualTimers());
  await state.load('Opportunity');
  assert.equal(state.dirty, false);
  assert.equal(state.canSave, false);
  Object.assign(state.form, { label: 'Days open', name: 'Days_Open', formula: '1' });
  assert.equal(state.canSave, false, 'name must end in __c');
  state.form.name = ' Days_Open__c ';
  assert.equal(state.canSave, true);
  assert.deepEqual(state.payload(), { object: 'Opportunity', name: 'Days_Open__c', label: 'Days open', formula: '1', returnType: 'Number', precision: 18, scale: 2, blankAsZero: true });
  state.form.scale = 19;
  assert.equal(state.canSave, false, 'scale over the precision');
  state.form.returnType = 'Text';
  assert.equal(state.canSave, true);
  assert.equal(state.payload().precision, 0);
  assert.equal(state.payload().scale, 0);
  assert.equal(state.dirty, true);
});

test('the definition is checked after typing stops, and a stale answer is dropped', async () => {
  const timers = manualTimers();
  let release: (r: { ok: boolean; problems: { message: string; line: number; col: number }[] }) => void = () => undefined;
  const api = fakeApi({ check: async p => { api.calls.push(`check:${p.returnType}:${p.formula}`); return new Promise(resolve => { release = resolve; }); } });
  const state = new FieldEditorState(t, api, timers);
  await state.load('Opportunity');
  state.form.formula = 'LEN(Name';
  state.definitionChanged();
  assert.equal(state.checkStatus, 'checking');
  assert.equal(timers.delay, CHECK_DELAY);
  assert.deepEqual(api.calls, []);
  timers.fire();
  const stale = release;
  state.form.formula = 'LEN(Name)';
  state.definitionChanged();
  timers.fire();
  stale({ ok: false, problems: [{ message: "Syntax error.  Missing ')'", line: 1, col: 9 }] });
  await settle();
  assert.equal(state.checkStatus, 'checking', 'the answer for the old text is ignored');
  release({ ok: true, problems: [] });
  await settle();
  assert.deepEqual(state.checkMessages(), ['Syntax OK']);
  assert.deepEqual(api.calls, ['check:Number:LEN(Name', 'check:Number:LEN(Name)']);
  state.form.formula = '  ';
  state.definitionChanged();
  assert.equal(state.checkStatus, 'idle');
  assert.equal(timers.pending, false);
});

test('problems show with their line and column', async () => {
  const timers = manualTimers();
  const api = fakeApi({ check: async () => ({ ok: false, problems: [{ message: 'Field Nope__c does not exist. Check spelling.', line: 2, col: 5 }] }) });
  const state = new FieldEditorState(t, api, timers);
  await state.load('Opportunity');
  state.form.formula = 'Nope__c';
  await state.runCheck();
  assert.equal(state.checkStatus, 'problems');
  assert.deepEqual(state.checkMessages(), ['Line 2, column 5: Field Nope__c does not exist. Check spelling.']);
});

test('editing loads the field, checks it, and saves with PATCH', async () => {
  const sent: string[] = [];
  const api = fakeApi({ get: async () => field({ returnType: 'Text', precision: 0, scale: 0, blankAsZero: false }), update: async (name, p) => { sent.push(`${name}:${p.formula}`); return field(p); } });
  const state = new FieldEditorState(t, api, manualTimers());
  await state.load('Opportunity', 'Opportunity.Days_Open__c');
  await settle();
  assert.equal(state.form.returnType, 'Text');
  assert.equal(state.form.blankAsZero, false);
  assert.equal(state.dirty, false);
  assert.equal(api.calls.length, 1, 'an existing formula is checked once on load');
  state.form.formula = 'Name';
  assert.equal(state.dirty, true);
  assert.ok(await state.save());
  assert.deepEqual(sent, ['Opportunity.Days_Open__c:Name']);
  assert.equal(state.dirty, false);
});

test('a refused save keeps the form and lists the formula problems', async () => {
  const error = new ApiError(400, 'INVALID_FORMULA'); error.message = 'Field Nope__c does not exist. Check spelling.';
  error.problems = [{ message: 'Field Nope__c does not exist. Check spelling.', line: 1, col: 1 }];
  const state = new FieldEditorState(t, fakeApi({ create: async () => { throw error; } }), manualTimers());
  await state.load('Opportunity');
  Object.assign(state.form, { label: 'Bad', name: 'Bad__c', formula: 'Nope__c' });
  assert.equal(await state.save(), null);
  assert.equal(state.saveError, 'Field Nope__c does not exist. Check spelling.');
  assert.deepEqual(state.saveProblemMessages(), ['Line 1, column 1: Field Nope__c does not exist. Check spelling.']);
  assert.equal(state.dirty, true);
});

test('a formula field modal falls back to the formula fields list', () => {
  const route = (path: string) => ({ path, params: { object: 'Opportunity' }, query: {}, meta: {} });
  assert.deepEqual(fallbackLayers(route('/setup/objects/Opportunity/formula-fields/new') as never), { page: '/setup/objects/Opportunity/formula-fields' });
  assert.deepEqual(fallbackLayers(route('/setup/objects/Opportunity/validation-rules/new') as never), { page: '/setup/objects/Opportunity/validation-rules' });
});
