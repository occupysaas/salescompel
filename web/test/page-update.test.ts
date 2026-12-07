import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope } from 'vue';
import { usePageUpdate } from '../src/app/page-update.ts';
test('a page update runs while its component is mounted and is skipped once it has unmounted', async () => {
  let updates = 0;
  const scope = effectScope();
  const update = scope.run(() => usePageUpdate(() => { updates++; }))!;
  assert.equal(await update(), true);
  assert.equal(updates, 1);
  // A modal closed while its record was still loading: focusing the page heading now would
  // steal focus and scroll from the page underneath.
  const pending = update();
  scope.stop();
  assert.equal(await pending, false);
  assert.equal(await update(), false);
  assert.equal(updates, 1);
});
