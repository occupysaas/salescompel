import { ApiError, type Field } from '../api.ts';
import { fieldPath } from './columns.ts';
import { describe, sobjects } from './metadata.ts';
/** The paths that give one lookup column its record's name. */
export interface RelatedName { field: string; paths: string[] }
/**
 * The lookup columns whose record's name this person can read. The query fails as a whole when it asks for a
 * name they can't, so those columns are left out and show the id.
 */
export async function relatedNames(columns: Field[]): Promise<RelatedName[]> {
  const lookups = columns.filter(f => f.type === 'reference' && f.relationshipName && f.referenceTo?.length);
  if (!lookups.length) return [];
  const objects = await sobjects();
  const found = await Promise.all(lookups.map(async (f): Promise<RelatedName | null> => {
    // A lookup to several objects reads as one object that always has Name and Type.
    if (f.referenceTo!.length > 1) return { field: f.name, paths: [fieldPath(f), `${f.relationshipName}.Type`] };
    const target = f.referenceTo![0]!;
    if (!objects.some(o => o.name === target && o.queryable)) return null;
    try {
      return (await describe(target)).fields.some(x => x.name === 'Name') ? { field: f.name, paths: [fieldPath(f)] } : null;
    } catch (e) { if (e instanceof ApiError && [403, 404].includes(e.status)) return null; throw e; }
  }));
  return found.filter(n => n !== null);
}
/** Adds columns to a query. Inspects only the outer projection: a child query can select the same fields. */
export function addColumns(query: string, columns: string[]): string {
  const missing = new Set(columns);
  let depth = 0;
  for (const match of query.matchAll(/'(?:\\.|[^'\\])*'|[()]|[\w.]+/g)) {
    const token = match[0];
    if (token === '(') depth++;
    else if (token === ')') depth--;
    else if (!depth) {
      if (token.toUpperCase() === 'FROM') {
        if (!missing.size) return query;
        const projection = query.slice(0, match.index).trimEnd();
        return projection + ',' + [...missing].join(',') + query.slice(projection.length);
      }
      for (const name of missing) if (name.toLowerCase() === token.toLowerCase()) missing.delete(name);
    }
  }
  return query;
}
/** Sorts by the name a lookup column shows instead of its id. Matches the end of a saved view's query only. */
export function sortByName(query: string, names: RelatedName[]): string {
  return query.replace(/ ORDER BY (\w+)(?= (?:ASC|DESC) NULLS (?:FIRST|LAST)(?:, Id ASC NULLS FIRST)?$)/, (all, field: string) => {
    const name = names.find(n => n.field === field);
    return name?.paths.length === 1 ? ` ORDER BY ${name.paths[0]}` : all;
  });
}
