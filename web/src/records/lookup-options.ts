import { api } from '../api.ts';

import { describe } from './metadata.ts';

export async function lookupOptions(target?: string, term = '') {
  if (!target || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(target)) return [];
  try {
    const fields = (await describe(target)).fields;
    const persons = target === 'Contact' && fields.some(f => f.name === 'IsPersonAccount');
    const nameField = fields.find(f => f.nameField)?.name ?? fields.find(f => f.name === 'Name')?.name ?? 'Id';
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(nameField)) return [];
    const selection = nameField === 'Id' ? 'Id' : `Id,${nameField}`;
    const columns = selection + (persons ? ',IsPersonAccount' : '');
    type Row = { Id: string } & Record<string, unknown>;
    if (term && nameField === 'Id') return [];
    // Match partial names, treating quotes and LIKE wildcard characters literally.
    const literal = term.replace(/[\\'%_]/g, char => '\\' + char);
    const where = term ? ` WHERE ${nameField} LIKE '%${literal}%'` : '';
    const q = `SELECT ${columns} FROM ${target}${where} ORDER BY ${nameField} LIMIT ${term ? 25 : 200}`;
    const { records: rows } = await api<{ records: Row[] }>(`query?q=${encodeURIComponent(q)}`);
    return rows.map(r => ({ id: r.Id, name: String(r[nameField] ?? r.Id), ...(r.IsPersonAccount ? { person: true } : {}) }));
  } catch { return []; }
}

// Report fields carry a path but omit the reference metadata available in list views.
export async function filterTargets(
  object: string, path: string, references?: string[],
  metadata = describe,
): Promise<string[]> {
  if (references?.length) return references;
  const parts = path.split('.');
  const name = parts.pop();
  try {
    for (const relationship of parts) {
      const fields = (await metadata(object)).fields;
      const targets = fields.find(f => f.relationshipName === relationship)?.referenceTo;
      if (targets?.length !== 1) return [];
      object = targets[0]!;
    }
    if (name === 'Id') return [object];
    return (await metadata(object)).fields.find(f => f.name === name)?.referenceTo ?? [];
  } catch {
    // A restricted describe must leave manual ID entry usable.
    return [];
  }
}
