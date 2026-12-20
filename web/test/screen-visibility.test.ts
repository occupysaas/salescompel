import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { parseBody, RawNumber } from '../src/records/fields.ts';
import { visibleFields } from '../src/flows/screen-visibility.ts';
import type { Answers, ScreenView } from '../src/flows/screen-flows-api.ts';

const cases = parseBody(readFileSync(new URL('../../internal/flow/run/testdata/visibility.json', import.meta.url), 'utf8')) as
  { name: string; view: ScreenView; answers: Answers; visible: string[] }[];
for (const c of cases) test('screen visibility: ' + c.name, () => {
  assert.deepEqual([...visibleFields(c.view, c.answers)].sort(), c.visible);
});

test('screen visibility rounds a signed decimal exactly and compares both sides without binary rounding', () => {
  const view = cases.find(c => c.name === 'number date and valueField')!.view;
  const n = (s: string) => new RawNumber(s);
  for (const [left, right, greater] of [
    ['9007199254740992.005', '9007199254740992', true],
    ['-9007199254740992', '-9007199254740992.005', true],
    ['9007199254740992.0049', '9007199254740992', false],
  ] as const) assert.equal(visibleFields(view, { N: n(left), M: n(right) }).has('Greater'), greater);
});
