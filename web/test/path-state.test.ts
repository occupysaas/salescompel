import test from 'node:test';
import assert from 'node:assert/strict';
import { pathSteps, nextStage, pathActions, nextFocus, closeChoices, pathError, stageErrorLocation, dialogTabStops, stepButtonState } from '../src/records/path-state.ts';
const names = ['Prospecting', 'Qualification', 'Needs Analysis', 'Value Proposition', 'ID Decision Makers', 'Perception Analysis', 'Proposal/Price Quote', 'Negotiation/Review', 'Closed Won', 'Closed Lost'];
const stages = names.map((name, i) => ({ ApiName: name, MasterLabel: `Label ${name}`, SortOrder: i + 1, IsClosed: i >= 8, IsWon: i === 8 }));
test('D38-01 steps collapse closed stages and mark progression', () => {
  const steps = pathSteps(stages, names[2]!);
  assert.deepEqual(steps.map(s => s.state), ['complete', 'complete', 'current', 'open', 'open', 'open', 'open', 'open', 'closed']);
  assert.equal(steps[2]?.label, 'Label Needs Analysis');
  assert.equal(steps.at(-1)?.collapsedClosed, true);
  assert.notEqual(steps.at(-1)?.label, 'path.closed');
  assert.equal(nextStage(stages, names[2]!), names[3]);
  assert.equal(nextStage(stages, names[7]!), null);
  assert.equal(nextStage(stages, names[9]!), null);
});
test('closed lost marks every open step complete and retains the data label', () => {
  const steps = pathSteps(stages, names[9]!);
  assert.ok(steps.slice(0, -1).every(s => s.state === 'complete'));
  assert.equal(steps.at(-1)?.label, 'Label Closed Lost');
  assert.equal(steps.at(-1)?.apiName, names[9]);
});
test('actions target the next/current stage or open the close dialog, and respect edit permission', () => {
  const steps = pathSteps(stages, names[2]!);
  assert.deepEqual(pathActions(steps, names[2]!, true), [{ key: 'path.markComplete', target: names[3] }]);
  assert.deepEqual(pathActions(steps, names[0]!, true), [{ key: 'path.markCurrent', target: names[0] }]);
  assert.deepEqual(pathActions(steps, steps.at(-1)!.apiName, true), [{ key: 'path.closeTitle', target: null }]);
  assert.deepEqual(pathActions(steps, names[2]!, false), []);
  assert.deepEqual(pathActions(pathSteps(stages, names[7]!), names[7]!, true), []);
  assert.deepEqual(pathActions(steps, 'missing', true), []);
  assert.deepEqual(closeChoices(stages, [{ value: names[8]!, label: 'Localized win' }]).map(s => s.MasterLabel), ['Localized win', 'Label Closed Lost']);
});
test('arrow focus wraps and reverses horizontally for RTL; other keys keep focus', () => {
  assert.equal(nextFocus(0, 'ArrowLeft', 9, false), 8);
  assert.equal(nextFocus(8, 'ArrowRight', 9, false), 0);
  assert.equal(nextFocus(0, 'ArrowLeft', 9, true), 1);
  assert.equal(nextFocus(1, 'ArrowRight', 9, true), 0);
  assert.equal(nextFocus(0, 'ArrowDown', 9, true), 1);
  assert.equal(nextFocus(2, 'Escape', 9, false), 2);
});
test('record-level denial maps to the existing localized form denial key', () => {
  assert.equal(pathError('INSUFFICIENT_ACCESS_OR_READONLY'), 'record.editDenied');
  assert.equal(pathError('INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST'), 'INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST');
});

test('collapsed-closed flag does not confuse a data label with a translation key', () => {
  const literal = stages.map(s => ({ ...s, MasterLabel: 'path.closed' }));
  const steps = pathSteps(literal, names[9]!);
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
  const labels = [{ value: names[0]!, label: 'Localized prospect' }, { value: names[8]!, label: 'Localized win' }];
  const open = pathSteps(stages, names[0]!, labels);
  assert.equal(open[0]?.label, 'Localized prospect');
  assert.equal(open[1]?.label, 'Label Qualification');
  const closed = pathSteps(stages, names[8]!, labels);
  assert.equal(closed.at(-1)?.label, 'Localized win');
  assert.equal(closeChoices(stages, labels)[0]?.MasterLabel, closed.at(-1)?.label);
});
