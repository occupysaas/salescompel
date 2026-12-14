import { api, ApiError, type Field, type Description } from '../api.ts';
import { describe, sobjects, type RelatedList } from './metadata.ts';
export interface ResolvedRelatedList extends RelatedList { description: Description; columnFields?: Field[] }
export interface StoredField { name: string; label: string; type: string }
export interface RollupInfo { name: string; status: 'ready' | 'calculating' | 'failed' }
export { errorCode } from './errors.ts';
export async function readableRelated(lists: RelatedList[]): Promise<ResolvedRelatedList[]> {
  if (!lists.length) return [];
  const objects = await sobjects();
  const visible = await Promise.all(lists.map(async rl => {
    if (!objects.some(o => o.name === rl.sobject && o.queryable)) return null;
    let d: Description;
    try { d = await describe(rl.sobject); }
    catch (e) { if (e instanceof ApiError && [403, 404].includes(e.status)) return null; throw e; }
    const readable = new Set(d.fields.map(f => f.name));
    if (!rl.columns.length || ![rl.field, ...(rl.sort ?? []).map(s => s.column)].every(f => readable.has(f))) return null;
    const columns: RelatedList["columns"] = [];
    const columnFields: Field[] = [];
    for (const c of rl.columns) {
      let field = d.fields.find(f => f.name === c.name);
      if (!field && c.name.includes('.')) {
        const parts = c.name.split('.');
        if (parts.length !== 2) continue;
        const [relationship, name] = parts;
        const lookup = d.fields.find(f => f.relationshipName === relationship);
        const target = lookup?.referenceTo?.[0];
        if (!target || !objects.some(o => o.name === target && o.queryable)) continue;
        try { field = (await describe(target)).fields.find(f => f.name === name); }
        catch (e) { if (e instanceof ApiError && [403, 404].includes(e.status)) continue; throw e; }
        if (!field) continue;
      }
      if (!field) return null;
      columns.push(c);
      columnFields.push({ ...field, name: c.name, label: c.label });
    }
    if (!columns.length) return null;
    return { ...rl, columns, description: d, columnFields };
  }));
  return visible.filter((rl): rl is NonNullable<typeof rl> => rl !== null);
}
export async function corporateCurrency(): Promise<string> {
  const q = 'SELECT DefaultCurrencyIsoCode FROM Organization';
  const page = await api<{ records: { DefaultCurrencyIsoCode?: string }[] }>(`query?q=${encodeURIComponent(q)}`);
  return page.records[0]?.DefaultCurrencyIsoCode ?? 'USD';
}
