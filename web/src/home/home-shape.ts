// Turns query rows into what the home pages show: figures, and the points of a chart.
import type { CardResult, Row } from './home-api.ts';

/** One bar. A kind marks the bars with no name of their own, which the page names in the person's language. */
export interface Point { label: string; value: number; count?: number; kind?: 'none' | 'other' }

/** A query's number, which may be null (a sum over no records) or a RawNumber (more digits than a double holds). */
export const number = (value: unknown): number => {
  const n = value === null || value === undefined ? 0 : Number(String(value));
  return Number.isFinite(n) ? n : 0;
};
const pad = (n: number) => String(n).padStart(2, '0');

export const figure = (rows: Row[]) => ({ value: number(rows[0]?.total), count: number(rows[0]?.n) });

/** Open deals by stage, in the order of the sales process; a stage that is no longer active goes last. */
export function byStage(rows: Row[], stages: string[]): Point[] {
  const at = (label: string) => stages.includes(label) ? stages.indexOf(label) : stages.length;
  return rows.map(r => ({ label: String(r.StageName ?? ''), value: number(r.total), count: number(r.n) })).sort((a, b) => at(a.label) - at(b.label));
}

/** The n months up to today's, labeled YYYY-MM; a month without rows is zero. */
export function lastMonths(rows: Row[], today: string, n: number): Point[] {
  const last = Number(today.slice(0, 4)) * 12 + Number(today.slice(5, 7)) - 1;
  return Array.from({ length: n }, (_, i) => {
    const at = last - n + 1 + i, year = Math.floor(at / 12), month = at % 12 + 1;
    const row = rows.find(r => number(r.y) === year && number(r.m) === month);
    return { label: `${year}-${pad(month)}`, value: number(row?.total), count: number(row?.n) };
  });
}

/** Counts per week, given newest first, as points from oldest to newest, each labeled with its Sunday. */
export function lastWeeks(counts: number[], today: string): Point[] {
  const day = new Date(`${today}T00:00:00Z`);
  day.setUTCDate(day.getUTCDate() - day.getUTCDay());
  return counts.map((value, ago) => {
    const sunday = new Date(day);
    sunday.setUTCDate(day.getUTCDate() - 7 * ago);
    return { label: sunday.toISOString().slice(0, 10), value };
  }).reverse();
}

/** Leads by source, most first. More than max become the largest ones and a last bar for the others. */
export function topSources(rows: Row[], max: number): Point[] {
  const none = rows.filter(r => !r.LeadSource).reduce((sum, r) => sum + number(r.n), 0);
  const points: Point[] = rows.filter(r => r.LeadSource).map(r => ({ label: String(r.LeadSource), value: number(r.n) }));
  if (none) points.push({ label: '', value: none, kind: 'none' });
  points.sort((a, b) => b.value - a.value);
  if (points.length <= max) return points;
  const rest = points.slice(max - 1).reduce((sum, p) => sum + p.value, 0);
  return [...points.slice(0, max - 1), { label: '', value: rest, kind: 'other' }];
}

/** The second result where the first is not available; an error stays the first one's, and is not hidden by the second. */
export function unlessHidden(first: CardResult | undefined, second: CardResult | undefined): CardResult | undefined {
  return first?.state === 'hidden' ? second : first;
}

/** The first result, once all of them are there: an error in one is the card's error, and an extra without access is left out. */
export function allOk(main: CardResult | undefined, ...extras: (CardResult | undefined)[]): CardResult | undefined {
  if (main?.state === 'hidden') return main;
  const all = [main, ...extras];
  return all.includes(undefined) ? undefined : all.find(r => r!.state === 'error') ?? main;
}
export const rowsOf = (result: CardResult | undefined): Row[] => result?.state === 'ok' ? result.rows : [];
