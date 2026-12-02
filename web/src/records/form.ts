import type { Description } from '../api.ts';
/** The route query has already been decoded by the router. */
export function parentPrefill(query: string, d: Description): Record<string, string> | null {
  const match = /^([A-Za-z_][A-Za-z0-9_]*):([A-Za-z0-9]{15}|[A-Za-z0-9]{18})$/.exec(query);
  if (!match) return null;
  const [, name, id] = match;
  return d.fields.some(f => f.name === name && f.type === 'reference' && f.createable) ? { [name]: id } : null;
}
