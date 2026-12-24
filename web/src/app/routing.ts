import registry from '../../../locales/languages.json' with { type: 'json' };
import { matchLanguage } from '../i18n-core.ts';

export function canonicalObject(name: string, objects: { name: string; queryable: boolean }[]): string | null {
  return objects.find(o => o.queryable && o.name.toLowerCase() === name.toLowerCase())?.name ?? null;
}
export function signedOutRedirect(fullPath: string) {
  return { path: '/signed-out', query: { return: `#${fullPath}` } };
}
export function sessionLanguage(key: string, stored: string): string {
  return matchLanguage(registry.languages, stored)?.code ?? matchLanguage(registry.languages, key)?.code ?? 'en_US';
}
interface CurrentRoute {
  path: string;
  fullPath: string;
  query: Record<string, unknown>;
  matched: readonly unknown[];
}
export function sessionEndedRedirect(current: CurrentRoute, reason: 'expired' | 'signedOut', logoutError = false) {
  // During initial navigation the guard owns the requested deep-link redirect.
  if (!current.matched.length) return null;
  const returnRoute = current.path === '/signed-out' ? current.query.return : `#${current.fullPath}`;
  return { path: '/signed-out', query: {
    ...(typeof returnRoute === 'string' ? { return: returnRoute } : {}), reason, ...(logoutError ? { logoutError: '1' } : {}),
  } };
}
