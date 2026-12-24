import { ref, watch, type Ref } from 'vue';
import type { PreferenceReader } from '../preferences-core.ts';
import { areaFor, type NavItem } from './navigation.ts';
export const SIDEBAR_KEY = 'salescompel.sidebar';
export const AREA_KEY = 'salescompel.navArea';
export function readCollapsed(storage: PreferenceReader | undefined): boolean {
  try { return storage?.getItem(SIDEBAR_KEY) === 'collapsed'; } catch { return false; }
}
export function readArea(storage: PreferenceReader | undefined): string {
  try { return storage?.getItem(AREA_KEY) ?? ''; } catch { return ''; }
}
/** The selected area: that of the page, or the tile pressed since. kept outlives a reload, for pages in several menus. */
export function useNavArea(areas: Ref<NavItem[]>, path: Ref<string>, kept: Ref<string>) {
  const area = ref('');
  let pressed = false;
  function follow() {
    show(areaFor(areas.value, area.value || kept.value, path.value));
  }
  function show(key: string) {
    area.value = key;
    // Only an area with a menu is worth keeping; Home follows from its address.
    if (areas.value.some(a => a.key === key && a.children)) kept.value = key;
  }
  function select(key: string) { pressed = true; show(key); }
  watch(path, () => { pressed = false; follow(); });
  // The object list and Setup access arrive after the page: they may add its entry, but never undo a press.
  watch(areas, () => { if (!pressed) follow(); });
  follow();
  return { area, select };
}
