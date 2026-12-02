export function canonicalObject(name: string, objects: { name: string; queryable: boolean }[]): string | null {
  return objects.find(o => o.queryable && o.name.toLowerCase() === name.toLowerCase())?.name ?? null;
}
export function signedOutRedirect(fullPath: string) {
  return { path: '/signed-out', query: { return: `#${fullPath}` } };
}
export function sessionLanguage(key: string, stored: string): string {
  const map: Record<string, string> = { en_US: 'en_US', fr: 'fr', de: 'de', pt_BR: 'pt_BR', iw: 'iw', he: 'iw' };
  return map[stored] ?? map[key] ?? 'en_US';
}
interface CurrentRoute {
  path: string;
  fullPath: string;
  query: Record<string, unknown>;
  matched: readonly unknown[];
}
export function sessionEndedRedirect(current: CurrentRoute, reason: 'expired' | 'signedOut', logoutError = false) {
  // During initial navigation the guard owns the requested deep-link redirect.
  if (!current.matched.length || current.path === '/preview' || current.path.startsWith('/preview/')) return null;
  const returnRoute = current.path === '/signed-out' ? current.query.return : `#${current.fullPath}`;
  return { path: '/signed-out', query: {
    ...(typeof returnRoute === 'string' ? { return: returnRoute } : {}), reason, ...(logoutError ? { logoutError: '1' } : {}),
  } };
}
