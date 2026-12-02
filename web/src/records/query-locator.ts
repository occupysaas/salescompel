// Return only the query resource path; api() supplies the current API version.
export function queryLocator(path: string): string {
  // Reject ambiguous raw paths before URL parsing can normalize traversal.
  if (/[\\%\s?#@]/.test(path) || path.includes('..') || /(^|\/)\.(\/|$)/.test(path) || path.startsWith('//')) throw new Error('INVALID_LOCATOR');
  const url = new URL(path, location.origin);
  const match = url.pathname.match(/^\/services\/data\/v\d+\.\d+\/query\/([A-Za-z0-9-]+)$/);
  if (url.origin !== location.origin || !match || url.search || url.hash || url.username || url.password) throw new Error('INVALID_LOCATOR');
  return `query/${match[1]}`;
}
