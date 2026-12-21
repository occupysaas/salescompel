import { api } from '../api.ts';

import { describe } from './metadata.ts';

export async function lookupOptions(target?: string, useDescribedName = false) {
  if (!target || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(target)) return [];
  try {
    const fields = useDescribedName || target === 'Contact' ? (await describe(target)).fields : [];
    const persons = target === 'Contact' && fields.some(f => f.name === 'IsPersonAccount');
    const nameField = useDescribedName ? fields.find(f => f.nameField)?.name ?? 'Id' : 'Name';
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(nameField)) return [];
    const selection = nameField === 'Id' ? 'Id' : `Id,${nameField}`;
    const q = `SELECT ${selection}${persons ? ',IsPersonAccount' : ''} FROM ${target} ORDER BY ${nameField} LIMIT 200`;
    const result = await api<{ records: ({ Id: string } & Record<string, unknown>)[] }>(`query?q=${encodeURIComponent(q)}`);
    return result.records.map(r => ({ id: r.Id, name: String(r[nameField] ?? r.Id), ...(r.IsPersonAccount ? { person: true } : {}) }));
  } catch { return []; }
}
