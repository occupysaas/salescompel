import { loadObjects } from '../app/catalog.ts';
import { errorCode } from '../records/errors.ts';
import { runCards, type CardResult, type Row } from './home-api.ts';
import type { Queries } from './home-queries.ts';

/** Cards that don't come from a query, such as list emails. One with objects needs access to at least one of them. */
export type Sources = Record<string, { objects?: string[]; load: () => Promise<Row[]> }>;
const openObjects = async () => new Set((await loadObjects()).map(o => o.name));

/** What a home page has loaded, by card. A card without a result yet is loading. */
export class HomeState {
  cards: Record<string, CardResult> = {};
  loading = false;
  private queries: Queries = {}; private sources: Sources = {}; private version = 0;
  /** The number of the latest request for each card: only its answer counts. */
  private latest: Record<string, number> = {}; private requests = 0;
  private run: (queries: Record<string, string>) => Promise<Record<string, CardResult>>; private open: () => Promise<Set<string>>;
  constructor(run: (queries: Record<string, string>) => Promise<Record<string, CardResult>> = runCards, open: () => Promise<Set<string>> = openObjects) { this.run = run; this.open = open; }

  /** Whether every card is hidden, so that the page is empty. */
  get nothing(): boolean {
    const keys = [...Object.keys(this.queries).filter(key => !this.queries[key]!.helper), ...Object.keys(this.sources)];
    return keys.length > 0 && keys.every(key => this.cards[key]?.state === 'hidden');
  }
  /** keep leaves the old answers on screen until the new ones arrive, for the same question asked again. */
  async load(queries: Queries, sources: Sources = {}, keep = false): Promise<void> {
    const version = ++this.version;
    this.queries = queries; this.sources = sources; this.loading = true;
    if (!keep) { this.cards = {}; this.latest = {}; }
    // Without the object list the server decides, query by query.
    const open = await this.open().catch(() => null);
    if (version !== this.version) return;
    const needs = [...Object.keys(queries).map(key => [key, [queries[key]!.object]] as const), ...Object.keys(sources).map(key => [key, sources[key]!.objects] as const)];
    const allowed = needs.filter(([, objects]) => !open || !objects || objects.some(o => open.has(o))).map(([key]) => key);
    for (const [key] of needs) if (!allowed.includes(key)) this.cards[key] = { state: 'hidden' };
    await this.fetch(allowed);
    if (version === this.version) this.loading = false;
  }
  /** Loads these cards again, with any helper that failed, and leaves the others. */
  async retry(...keys: string[]): Promise<void> {
    for (const key of keys) delete this.cards[key];
    const helpers = Object.keys(this.queries).filter(key => this.queries[key]!.helper && !keys.includes(key) && this.cards[key]?.state === 'error');
    await this.fetch([...keys, ...helpers]);
  }
  /** Late answers no longer count: the page is left. */
  cancel(): void { this.version++; this.latest = {}; this.loading = false; }

  private async fetch(keys: string[]): Promise<void> {
    const queries = keys.filter(key => this.queries[key]);
    const request = ++this.requests;
    for (const key of keys) this.latest[key] = request;
    const store = (cards: Record<string, CardResult>) => {
      for (const key of Object.keys(cards)) if (this.latest[key] === request) this.cards[key] = cards[key]!;
      for (const key of Object.keys(this.queries)) if (this.cards[key] && this.cards[this.queries[key]!.needs ?? '']?.state === 'hidden') this.cards[key] = { state: 'hidden' };
    };
    const failed = (error: unknown): CardResult => ({ state: 'error', code: errorCode(error) });
    await Promise.all([
      queries.length ? this.run(Object.fromEntries(queries.map(key => [key, this.queries[key]!.soql])))
        .catch(error => Object.fromEntries(queries.map(key => [key, failed(error)]))).then(store) : undefined,
      ...keys.filter(key => this.sources[key]).map(key => this.sources[key]!.load()
        .then((rows): CardResult => ({ state: 'ok', rows }), failed).then(result => store({ [key]: result }))),
    ]);
  }
}
