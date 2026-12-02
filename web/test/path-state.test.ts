import test from 'node:test';
import assert from 'node:assert/strict';
import { pathSteps, nextStage, pathActions, nextFocus, closeChoices, pathError } from '../src/records/path-state.ts';
const names = ['Prospecting', 'Qualification', 'Needs Analysis', 'Value Proposition', 'ID Decision Makers', 'Perception Analysis', 'Proposal/Price Quote', 'Negotiation/Review', 'Closed Won', 'Closed Lost'];
const stages = names.map((name, i) => ({ ApiName: name, MasterLabel: `Label ${name}`, SortOrder: i + 1, IsClosed: i >= 8, IsWon: i === 8 }));
test('D38-01 steps collapse closed stages and mark progression', () => {
  const steps = pathSteps(stages, names[2]!);
  assert.deepEqual(steps.map(s => s.state), ['complete', 'complete', 'current', 'open', 'open', 'open', 'open', 'open', 'closed']);
  assert.equal(steps[2]?.label, 'Label Needs Analysis');
  assert.equal(steps.at(-1)?.label, 'path.closed');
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
