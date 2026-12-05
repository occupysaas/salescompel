import test from 'node:test';
import assert from 'node:assert/strict';
import { leadPathSteps, nextFocus, stepButtonState } from '../src/records/path-state.ts';
import { appRoutes } from '../src/app/routes.ts';
import { createMemoryHistory, createRouter } from 'vue-router';
test('Lead steps exclude inactive and converted statuses, sort and use API labels', () => {
  const steps = leadPathSteps([
    { ApiName: 'b', MasterLabel: 'Second', SortOrder: 2, IsConverted: false },
    { ApiName: 'c', MasterLabel: 'Converted', SortOrder: 3, IsConverted: true },
    { ApiName: 'x', MasterLabel: 'Inactive', SortOrder: 0, IsConverted: false, IsActive: false },
    { ApiName: 'a', MasterLabel: 'First', SortOrder: 1, IsConverted: false },
  ], 'b', [{ value: 'a', label: 'Localized first' }]);
  assert.deepEqual(steps.map(s => [s.apiName, s.label, s.state]), [['a', 'Localized first', 'complete'], ['b', 'Second', 'current']]);
  assert.equal(nextFocus(0, 'ArrowRight', 2, true), 1);
  assert.deepEqual(stepButtonState(steps[0]!, 'b', false), { 'aria-disabled': true, 'aria-pressed': undefined });
});
test('Lead conversion route resolves to supplied component', () => {
  const component = {}; const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({ leadConvert: component }) });
  assert.equal(router.resolve('/r/Lead/example/convert').matched.at(-1)?.components?.default, component);
  assert.notEqual(router.resolve('/r/Account/example/convert').matched.at(-1)?.components?.default, component);
});
