import { queryLocator } from './query-locator.ts';
type Row = Record<string, unknown>;
export type Query = (path: string) => Promise<{ records: Row[]; nextRecordsUrl?: string }>;
export const rows = async (q: string, query: Query): Promise<Row[]> => {
  const out: Row[] = [];
  let path = `query?q=${encodeURIComponent(q)}`;
  while (path) { const page = await query(path); out.push(...page.records); path = page.nextRecordsUrl ? queryLocator(page.nextRecordsUrl) : ''; }
  return out;
};
