import { loadObjects } from '../app/catalog.ts';
import { errorCode } from '../records/errors.ts';
import { runCards, type CardResult, type Row } from './home-api.ts';
import type { Queries } from './home-queries.ts';

/** Cards that don't come from a query, such as list emails. */
export type Sources = Record<string, () => Promise<Row[]>>;
const openObjects = async () => new Set((await loadObjects()).map(o => o.name));

/** What a home page has loaded, by card. A card without a result yet is loading. */
export class HomeState {
  cards: Record<string, CardResult> = {};
  loading = false;
  private queries: Queries = {}; private sources: Sources = {}; private version = 0;
  private run: (queries: Record<string, string>) => Promise<Record<string, CardResult>>; private open: () => Promise<Set<string>>;
  constructor(run: (queries: Record<string, string>) => Promise<Record<string, CardResult>> = runCards, open: () => Promise<Set<string>> = openObjects) { this.run = run; this.open = open; }

  /** Whether every card is hidden, so that the page is empty. */
  get nothing(): boolean {
    const keys = [...Object.keys(this.queries), ...Object.keys(this.sources)];
    return keys.length > 0 && keys.every(key => this.cards[key]?.state === 'hidden');
  }
  async load(queries: Queries, sources: Sources = {}): Promise<void> {
    const version = ++this.version;
    this.queries = queries; this.sources = sources; this.cards = {}; this.loading = true;
    // Without the object list the server decides, query by query.
    const open = await this.open().catch(() => null);
    if (version !== this.version) return;
    const allowed = Object.keys(queries).filter(key => !open || open.has(queries[key]!.object));
    this.cards = Object.fromEntries(Object.keys(queries).filter(key => !allowed.includes(key)).map(key => [key, { state: 'hidden' }]));
    await this.fetch([...allowed, ...Object.keys(sources)], version);
    if (version === this.version) this.loading = false;
  }
  /** Loads these cards again and leaves the others. */
  async retry(...keys: string[]): Promise<void> {
    for (const key of keys) delete this.cards[key];
    await this.fetch(keys, this.version);
  }
  /** Late answers no longer count: the page is left. */
  cancel(): void { this.version++; this.loading = false; }

  private async fetch(keys: string[], version: number): Promise<void> {
    const queries = keys.filter(key => this.queries[key]);
    const store = (cards: Record<string, CardResult>) => { if (version === this.version) Object.assign(this.cards, cards); };
    const failed = (error: unknown): CardResult => ({ state: 'error', code: errorCode(error) });
    await Promise.all([
      queries.length ? this.run(Object.fromEntries(queries.map(key => [key, this.queries[key]!.soql])))
        .catch(error => Object.fromEntries(queries.map(key => [key, failed(error)]))).then(store) : undefined,
      ...keys.filter(key => this.sources[key]).map(key => this.sources[key]!()
        .then((rows): CardResult => ({ state: 'ok', rows }), failed).then(result => store({ [key]: result }))),
    ]);
  }
}
