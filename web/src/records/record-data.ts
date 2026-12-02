import { api, ApiError, type Description } from '../api.ts';
import { describe, sobjects, type RelatedList } from './metadata.ts';
export interface ResolvedRelatedList extends RelatedList { description: Description }
export interface StoredField { name: string; label: string; type: string }
export function errorCode(e: unknown): string { return e instanceof ApiError ? e.code : e instanceof Error && /^INVALID_/.test(e.message) ? e.message : 'REQUEST_FAILED'; }
export async function readableRelated(lists: RelatedList[]): Promise<ResolvedRelatedList[]> {
  if (!lists.length) return [];
  const objects = await sobjects();
  const visible = await Promise.all(lists.map(async rl => {
    if (!objects.some(o => o.name === rl.sobject && o.queryable)) return null;
    let d: Description;
    try { d = await describe(rl.sobject); }
    catch (e) { if (e instanceof ApiError && [403, 404].includes(e.status)) return null; throw e; }
    const readable = new Set(d.fields.map(f => f.name));
    return rl.columns.length && [rl.field, ...rl.columns.map(c => c.name), ...(rl.sort ?? []).map(s => s.column)].every(f => readable.has(f)) ? { ...rl, description: d } : null;
  }));
  return visible.filter((rl): rl is ResolvedRelatedList => rl !== null);
}
export async function corporateCurrency(): Promise<string> {
  const q = 'SELECT DefaultCurrencyIsoCode FROM Organization';
  const page = await api<{ records: { DefaultCurrencyIsoCode?: string }[] }>(`query?q=${encodeURIComponent(q)}`);
  return page.records[0]?.DefaultCurrencyIsoCode ?? 'USD';
}
