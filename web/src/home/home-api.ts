// Runs a home page's queries in one composite Batch request. Each part has its own status, so each card gets its own
// state: one refused query never hides the others.
import { api } from '../api.ts';

export type Row = Record<string, any>;
/** hidden: the person can't read the object or a field the card needs, so the card is left out. */
export type CardResult = { state: 'ok'; rows: Row[] } | { state: 'hidden' } | { state: 'error'; code: string };
export type Request = (path: string, method?: string, data?: unknown) => Promise<unknown>;

/** The most requests one batch may hold (docs/compat/plan-51-composite-graph-batch.md, B3). */
export const batchLimit = 25;
const noAccess = new Set(['INVALID_FIELD', 'INVALID_TYPE']);

function cardResult(part: { statusCode?: number; result?: any } | undefined): CardResult {
  if (part?.statusCode === 200) return { state: 'ok', rows: part.result?.records ?? [] };
  const code = Array.isArray(part?.result) && typeof part.result[0]?.errorCode === 'string' ? part.result[0].errorCode : 'REQUEST_FAILED';
  return noAccess.has(code) ? { state: 'hidden' } : { state: 'error', code };
}

export async function runCards(queries: Record<string, string>, request: Request = api): Promise<Record<string, CardResult>> {
  const keys = Object.keys(queries);
  if (!keys.length) return {};
  if (keys.length > batchLimit) throw new Error(`A page can run at most ${batchLimit} queries`);
  const answer = await request('composite/batch', 'POST', {
    haltOnError: false,
    batchRequests: keys.map(key => ({ method: 'GET', url: `v65.0/query?q=${encodeURIComponent(queries[key]!)}` })),
  }) as { results?: { statusCode?: number; result?: unknown }[] };
  return Object.fromEntries(keys.map((key, i) => [key, cardResult(answer.results?.[i])]));
}
