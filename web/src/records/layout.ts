import type { DescribeLayout, RelatedList } from './metadata.ts';
export interface ViewItem { label?: string; fields: string[] }
export interface ViewSection { heading: string; useHeading: boolean; columns: number; rows: ViewItem[][] }
export function sections(l: DescribeLayout, mode: 'detail' | 'edit'): ViewSection[] {
  const layout = l.layouts[0];
  const source = mode === 'edit' && layout?.editLayoutSections?.length ? layout.editLayoutSections : layout?.detailLayoutSections ?? [];
  return source.map(s => ({ heading: s.heading ?? '', useHeading: s.useHeading ?? false, columns: s.columns === 2 ? 2 : 1,
    rows: s.layoutRows.map(r => r.layoutItems.map(i => ({ label: i.label, fields: (i.layoutComponents ?? []).filter(c => c.type === 'Field').map(c => c.value) }))) }));
}
export const recordId = /^[a-zA-Z0-9]{15,18}$/;
const identifier = /^[A-Za-z_][A-Za-z0-9_]*$/;
export function relatedQuery(rl: RelatedList, parentId: string, limit: number): string {
  if (!recordId.test(parentId)) throw new Error('INVALID_ID');
  const names = [rl.sobject, rl.field, ...rl.columns.map(c => c.name), ...(rl.sort ?? []).map(s => s.column)];
  if (!names.every(n => n.split('.').every(p => identifier.test(p))) || !Number.isSafeInteger(limit) || limit < 0) throw new Error('INVALID_QUERY');
  const columns = [...new Set(['Id', ...rl.columns.map(c => c.name)])].join(',');
  const sort = (rl.sort ?? []).filter(s => s.column !== 'Id').map(s => `${s.column}${s.ascending ? '' : ' DESC'} NULLS LAST`);
  return `SELECT ${columns} FROM ${rl.sobject} WHERE ${rl.field} = '${parentId}' ORDER BY ${[...sort, 'Id'].join(', ')}${limit ? ` LIMIT ${limit}` : ''}`;
}
