import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope, nextTick, ref } from 'vue';
import { readCollapsed, useNavArea, SIDEBAR_KEY } from '../src/app/sidebar.ts';
import { liveNavigation, navigation } from '../src/app/navigation.ts';

const store = (value: string | null) => ({ getItem: () => value });
const throwing = { getItem: () => { throw new Error('denied'); } };

test('readCollapsed is true only for "collapsed"', () => {
  assert.equal(SIDEBAR_KEY, 'salescompel.sidebar');
  assert.equal(readCollapsed(store('collapsed')), true);
  assert.equal(readCollapsed(store('x')), false);
  assert.equal(readCollapsed(store(null)), false);
  assert.equal(readCollapsed(undefined), false);
  assert.equal(readCollapsed(throwing), false);
});

const objects = ['Contact', 'Lead', 'Opportunity', 'Account'].map(name => ({ name, label: name, labelPlural: name, queryable: true, createable: true }));
function setup(start: string, saved = '') {
  const areas = ref(liveNavigation(navigation, [], false)), path = ref(start), kept = ref(saved);
  const nav = effectScope().run(() => useNavArea(areas, path, kept))!;
  return { areas, path, kept, nav, load: () => { areas.value = liveNavigation(navigation, objects, false); } };
}
test('a tile shows its menu while the page stays, until the next page', async () => {
  const { path, nav, load } = setup('/'); load(); await nextTick();
  assert.equal(nav.area.value, 'home');
  nav.select('marketing'); assert.equal(nav.area.value, 'marketing');
  path.value = '/o/Contact'; await nextTick(); assert.equal(nav.area.value, 'marketing');
  path.value = '/o/Opportunity'; await nextTick(); assert.equal(nav.area.value, 'sales');
  path.value = '/o/Contact'; await nextTick(); assert.equal(nav.area.value, 'sales', 'the last area in use');
});
test('objects that arrive late select the area of the page, but never undo a press', async () => {
  const late = setup('/o/Opportunity'); assert.equal(late.nav.area.value, '');
  late.load(); await nextTick(); assert.equal(late.nav.area.value, 'sales');
  const pressed = setup('/o/Opportunity'); pressed.nav.select('settings');
  pressed.load(); await nextTick(); assert.equal(pressed.nav.area.value, 'settings');
});
test('a reload keeps the area of a page in several menus', async () => {
  const { nav, kept, load } = setup('/o/Contact', 'service');
  assert.equal(nav.area.value, 'service'); load(); await nextTick();
  assert.equal(nav.area.value, 'service'); assert.equal(kept.value, 'service');
});
test('Home is not kept, so a visit to it stores nothing', async () => {
  const { nav, kept, path, load } = setup('/'); load(); await nextTick();
  nav.select('home'); assert.equal(kept.value, '');
  path.value = '/o/Lead'; await nextTick(); assert.equal(kept.value, 'sales');
  path.value = '/'; await nextTick(); assert.equal(nav.area.value, 'home'); assert.equal(kept.value, 'sales');
});
