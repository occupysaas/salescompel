import test from 'node:test';
import assert from 'node:assert/strict';
import { pathSteps, nextStage, pathActions, nextFocus, closeChoices, pathError, stageErrorLocation, dialogTabStops, stepButtonState } from '../src/records/path-state.ts';
const names = ['Qualify', 'Meet & Present', 'Propose', 'Negotiate', 'Closed Won', 'Closed Lost'];
const stages = names.map((name, i) => ({ ApiName: name, MasterLabel: `Label ${name}`, SortOrder: i + 1, IsClosed: i >= 4, IsWon: i === 4 }));
test('D38-01 steps collapse closed stages and mark progression', () => {
  const steps = pathSteps(stages, names[2]!);
  assert.deepEqual(steps.map(s => s.state), ['complete', 'complete', 'current', 'open', 'closed']);
  assert.equal(steps[2]?.label, 'Label Propose');
  assert.equal(steps.at(-1)?.collapsedClosed, true);
  assert.notEqual(steps.at(-1)?.label, 'path.closed');
  assert.equal(nextStage(stages, names[2]!), names[3]);
  assert.equal(nextStage(stages, names[3]!), null);
  assert.equal(nextStage(stages, names[5]!), null);
});
test('closed lost marks every open step complete and retains the data label', () => {
  const steps = pathSteps(stages, names[5]!);
  assert.ok(steps.slice(0, -1).every(s => s.state === 'complete'));
  assert.equal(steps.at(-1)?.label, 'Label Closed Lost');
  assert.equal(steps.at(-1)?.apiName, names[5]);
});
test('actions target the next/current stage or open the close dialog, and respect edit permission', () => {
  const steps = pathSteps(stages, names[2]!);
  assert.deepEqual(pathActions(steps, names[2]!, true), [{ key: 'path.markComplete', target: names[3] }]);
  assert.deepEqual(pathActions(steps, names[0]!, true), [{ key: 'path.markCurrent', target: names[0] }]);
  assert.deepEqual(pathActions(steps, steps.at(-1)!.apiName, true), [{ key: 'path.closeTitle', target: null }]);
  assert.deepEqual(pathActions(steps, names[2]!, false), []);
  assert.deepEqual(pathActions(pathSteps(stages, names[3]!), names[3]!, true), []);
  assert.deepEqual(pathActions(steps, 'missing', true), [{ key: 'path.markComplete', target: names[3] }]);
  assert.deepEqual(closeChoices(stages, [{ value: names[4]!, label: 'Localized win' }]).map(s => s.MasterLabel), ['Localized win', 'Label Closed Lost']);
});
test('arrow focus wraps and reverses horizontally for RTL; other keys keep focus', () => {
  assert.equal(nextFocus(0, 'ArrowLeft', 5, false), 4);
  assert.equal(nextFocus(4, 'ArrowRight', 5, false), 0);
  assert.equal(nextFocus(0, 'ArrowLeft', 5, true), 1);
  assert.equal(nextFocus(1, 'ArrowRight', 5, true), 0);
  assert.equal(nextFocus(0, 'ArrowDown', 5, true), 1);
  assert.equal(nextFocus(2, 'Escape', 5, false), 2);
});
test('record-level denial maps to the existing localized form denial key', () => {
  assert.equal(pathError('INSUFFICIENT_ACCESS_OR_READONLY'), 'record.editDenied');
  assert.equal(pathError('INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST'), 'INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST');
});

test('collapsed-closed flag does not confuse a data label with a translation key', () => {
  const literal = stages.map(s => ({ ...s, MasterLabel: 'path.closed' }));
  const steps = pathSteps(literal, names[5]!);
  assert.equal(steps.at(-1)?.collapsedClosed, false);
  assert.equal(steps.at(-1)?.label, 'path.closed');
});
test('stage errors have one location, inside an open dialog or outside a closed one', () => {
  assert.equal(stageErrorLocation('INVALID_STAGE', true), 'dialog');
  assert.equal(stageErrorLocation('INVALID_STAGE', false), 'record');
  assert.equal(stageErrorLocation('record.editDenied', true), 'dialog');
  assert.equal(stageErrorLocation('', true), null);
});
test('dialog tab stops include only the checked radio or first enabled radio', () => {
  const won = { type: 'radio', name: 'stage', checked: false, disabled: false };
  const lost = { type: 'radio', name: 'stage', checked: true, disabled: false };
  const cancel = { type: 'button', name: '', disabled: false };
  const save = { type: 'submit', name: '', disabled: false };
  assert.deepEqual(dialogTabStops([won, lost, cancel, save]), [lost, cancel, save]);
  lost.checked = false;
  assert.deepEqual(dialogTabStops([won, lost, cancel, save]), [won, cancel, save]);
  won.disabled = true;
  assert.deepEqual(dialogTabStops([won, lost, cancel, save]), [lost, cancel, save]);
  lost.disabled = true; save.disabled = true;
  assert.deepEqual(dialogTabStops([won, lost, cancel, save]), [cancel]);
});
test('read-only steps are aria-disabled, focusable, and have no pressed state', () => {
  const step = pathSteps(stages, names[2]!)[2]!;
  assert.deepEqual(stepButtonState(step, step.apiName, false), { 'aria-disabled': true, 'aria-pressed': undefined });
  assert.deepEqual(stepButtonState(step, step.apiName, true), { 'aria-disabled': undefined, 'aria-pressed': true });
  assert.deepEqual(stepButtonState(step, names[0]!, true), { 'aria-disabled': undefined, 'aria-pressed': false });
});

test('path and close choices use describe picklist labels with MasterLabel fallback', () => {
  const labels = [{ value: names[0]!, label: 'Localized prospect' }, { value: names[4]!, label: 'Localized win' }];
  const open = pathSteps(stages, names[0]!, labels);
  assert.equal(open[0]?.label, 'Localized prospect');
  assert.equal(open[1]?.label, 'Label Meet & Present');
  const closed = pathSteps(stages, names[4]!, labels);
  assert.equal(closed.at(-1)?.label, 'Localized win');
  assert.equal(closeChoices(stages, labels)[0]?.MasterLabel, closed.at(-1)?.label);
});

test('inactive and unknown stages have no current step and advance to the first active open stage', () => {
  const mixed = [...stages.map(s => ({ ...s, IsActive: true })), { ApiName: 'Prospecting', MasterLabel: 'Inactive', SortOrder: null, IsClosed: false, IsWon: false, IsActive: false }];
  for (const current of ['Prospecting', 'No Such Stage']) {
    const steps = pathSteps(mixed, current);
    assert.equal(steps.length, 5);
    assert.ok(steps.every(s => s.state !== 'current' && s.state !== 'complete'));
    assert.equal(nextStage(mixed, current), 'Qualify');
    assert.deepEqual(pathActions(steps, current, true), [{ key: 'path.markComplete', target: 'Qualify' }]);
    assert.deepEqual(closeChoices(mixed).map(s => s.ApiName), ['Closed Won', 'Closed Lost']);
    assert.deepEqual(pathActions(steps, steps.at(-1)!.apiName, true), [{ key: 'path.closeTitle', target: null }]);
  }
  assert.equal(nextStage([], 'unknown'), null);
});
