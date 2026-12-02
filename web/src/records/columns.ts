import type { Description, Field } from '../api.ts';
import type { DescribeLayout } from './metadata.ts';
export function listColumns(d: Description, l: DescribeLayout): Field[] {
  const name = d.fields.find(f => f.nameField);
  const columns: Field[] = name ? [name] : [];
  const seen = new Set(columns.map(f => f.name));
  for (const row of l.layouts[0]?.detailLayoutSections?.[0]?.layoutRows ?? []) {
    for (const item of row.layoutItems) for (const component of item.layoutComponents ?? []) {
      if (component.type !== 'Field' || seen.has(component.value)) continue;
      const field = d.fields.find(f => f.name === component.value);
      if (!field || field.type === 'textarea' || ['address', 'location'].includes(field.type) || field.compoundFieldName) continue;
      if (field.type === 'reference' && !field.relationshipName) continue;
      seen.add(field.name);
      columns.push(field);
      if (columns.length >= (name ? 5 : 4)) return columns;
    }
  }
  return columns;
}
const identifier = /^[A-Za-z_][A-Za-z0-9_]*$/;
export function fieldPath(field: Field): string {
  const path = field.type === 'reference' ? `${field.relationshipName}.Name` : field.name;
  if (!path.split('.').every(part => identifier.test(part))) throw new Error('INVALID_FIELD');
  return path;
}
export function listQuery(object: string, cols: Field[], sort: string, dir: 'ASC' | 'DESC'): string {
  if (!identifier.test(object) || !['ASC', 'DESC'].includes(dir)) throw new Error('INVALID_QUERY');
  const field = cols.find(f => f.name === sort && f.sortable !== false);
  if (!field) throw new Error('INVALID_SORT');
  const selection = [...new Set(['Id', ...cols.map(fieldPath)])].join(',');
  return `SELECT ${selection} FROM ${object} ORDER BY ${fieldPath(field)} ${dir} NULLS LAST, Id`;
}
