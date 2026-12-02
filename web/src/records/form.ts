import type { Description } from '../api.ts';
import { sections, type ViewSection } from './layout.ts';
import type { DescribeLayout } from './metadata.ts';
/** The route query has already been decoded by the router. */
export function parentPrefill(query: string, d: Description): Record<string, string> | null {
  const match = /^([A-Za-z_][A-Za-z0-9_]*):([A-Za-z0-9]{15}|[A-Za-z0-9]{18})$/.exec(query);
  if (!match) return null;
  const [, name, id] = match;
  return d.fields.some(f => f.name === name && f.type === 'reference' && f.createable) ? { [name]: id } : null;
}

/** Compound placements become their readable component controls in forms. */
export function formSections(layout: DescribeLayout, description: Description): ViewSection[] {
  const seen = new Set<string>();
  return sections(layout, 'edit').map(section => ({ ...section,
    rows: section.rows.map(row => row.map(item => ({ ...item,
      fields: item.fields.flatMap(name => {
        const components = description.fields.filter(field => field.compoundFieldName === name);
        return components.some(field => field.createable || field.updateable) ? components.map(field => field.name) : [name];
      }).filter(name => { if (seen.has(name)) return false; seen.add(name); return true; }),
    })).filter(item => item.fields.length)).filter(row => row.length),
  })).filter(section => section.rows.length);
}
