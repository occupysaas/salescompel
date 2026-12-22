import type { PreferenceReader } from '../preferences-core.ts';
import { isCurrentNavigation, type NavItem } from './navigation.ts';
export const SIDEBAR_KEY = 'salescompel.sidebar';
export const GROUPS_KEY = 'salescompel.expandedNavGroups';
export function readCollapsed(storage: PreferenceReader | undefined): boolean {
  try { return storage?.getItem(SIDEBAR_KEY) === 'collapsed'; } catch { return false; }
}
export function readExpandedGroups(storage: PreferenceReader | undefined): string[] {
  try {
    const parsed: unknown = JSON.parse(storage?.getItem(GROUPS_KEY) ?? '[]');
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : [];
  } catch { return []; }
}
export function containsCurrent(item: NavItem, path: string): boolean {
  return isCurrentNavigation(item, path) || (item.children ?? []).some(child => containsCurrent(child, path));
}
export function groupOpen(key: string, expanded: readonly string[], current: boolean): boolean {
  return current || expanded.includes(key);
}
