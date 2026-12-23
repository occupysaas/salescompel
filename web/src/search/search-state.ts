import { api, ApiError, type ObjectSummary, type RecordData } from '../api.ts';
import { sobjects, describe, layouts } from '../records/metadata.ts';
import { limitCode } from '../records/errors.ts';
import { listColumns } from '../records/columns.ts';
export interface SearchObject { name: string; label: string; fields: string[]; secondary?: string }
export interface SearchRecord extends RecordData { Id: string; attributes: { type: string; url: string } }
interface Dependencies { objects: () => Promise<SearchObject[]>; request: (path: string) => Promise<unknown> }
/** The types a person can search, by plural label: the choices next to the search box. */
export function searchableTypes(objects: ObjectSummary[]): ObjectSummary[] {
  return objects.filter(o => o.searchable && o.queryable).sort((a, b) => a.labelPlural.localeCompare(b.labelPlural));
}
export async function searchObjects(): Promise<SearchObject[]> {
  const objects = (await sobjects()).filter(o => o.searchable && o.queryable);
  // Two calls an object: all at once would use up the server's burst for a user where many objects are searchable.
  return inTurn(objects, 8, async o => {
    const [d, l] = await Promise.all([describe(o.name), layouts(o.name)]);
    const columns = listColumns(d, l);
    const secondary = columns.find(f => f.name !== 'Name' && !f.nameField && f.name !== 'Id' && !['reference', 'id'].includes(f.type))?.name;
    const fields = ['Id', ...(d.fields.some(f => f.name === 'Name') ? ['Name'] : []), ...(secondary ? [secondary] : [])];
    return { name: o.name, label: o.labelPlural, fields, secondary };
  });
}
/** Maps items in order with at most limit calls under way. */
async function inTurn<T, R>(items: T[], limit: number, run: (item: T) => Promise<R>): Promise<R[]> {
  const results: R[] = [];
  let next = 0;
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (next < items.length) { const at = next++; results[at] = await run(items[at]!); }
  }));
  return results;
}
export function recordPath(row: SearchRecord): string {
  return `/r/${encodeURIComponent(row.attributes.type)}/${encodeURIComponent(row.Id)}`;
}
export class SearchState {
  /** The API name of the one object to search, or '' for all of them. */
  type = '';
  text = ''; rows: SearchRecord[] = []; objects: SearchObject[] = [];
  loading = false; message = ''; expanded = false; active = -1;
  limits: Record<string, number> = {};
  private version = 0;
  private timer?: ReturnType<typeof setTimeout>;
  private deps: Dependencies;
  constructor(deps: Dependencies = { objects: searchObjects, request: api }) { this.deps = deps; }
  get valid(): boolean {
    const words = this.text.split(/[\p{White_Space}()]+/u).filter(Boolean);
    // Raw q is escaped by parameterizedSearch, so operator words are literal terms.
    return words.length > 0 && words.every(w => [...w.replaceAll('*', '')].length >= 2);
  }
  get groups(): { object: SearchObject; rows: SearchRecord[] }[] {
    return this.objects.flatMap(object => {
      const rows = this.rows.filter(row => row.attributes.type === object.name);
      return rows.length ? [{ object, rows }] : [];
    });
  }
  /** The results page's query. */
  get query(): Record<string, string> { return this.type ? { q: this.text, type: this.type } : { q: this.text }; }
  get activeId(): string | undefined { return this.expanded && this.active >= 0 && this.rows[this.active] ? `global-search-option-${this.active}` : undefined; }
  private inScope(name: string): boolean { return !this.type || this.type === name || !this.objects.some(o => o.name === this.type); }
  /** Limits the search to one object, '' for all. An open box searches again. A type the user cannot search counts as all. */
  setType(type: string): void {
    if (type === this.type) return;
    this.type = type;
    if (this.expanded) void this.focus();
  }
  cancel(): void { this.version++; clearTimeout(this.timer); this.loading = false; }
  close(): void { this.cancel(); this.expanded = false; this.active = -1; }
  input(text: string): void {
    this.cancel(); this.text = text; this.rows = []; this.active = -1; this.expanded = true; this.message = '';
    if (!text.trim()) { void this.focus(); return; }
    if (!this.valid) { this.message = 'search.tooShort'; return; }
    const version = this.version;
    this.timer = setTimeout(() => { void this.run(version, 5); }, 250);
  }
  async focus(): Promise<void> {
    this.expanded = true;
    if (this.text.trim()) { this.input(this.text); return; }
    this.cancel(); this.rows = []; this.active = -1; this.message = '';
    const version = this.version;
    this.loading = true;
    try {
      const [objects, rows] = await Promise.all([
        this.deps.objects(), this.deps.request(`recent?limit=${this.type ? 200 : 10}`) as Promise<SearchRecord[]>,
      ]);
      if (version === this.version) { this.objects = objects; this.rows = rows.filter(r => this.inScope(r.attributes.type)).slice(0, 10); }
    } catch (error) { if (version === this.version) this.message = limitCode(error) ?? 'search.failed'; }
    finally { if (version === this.version) this.loading = false; }
  }
  async search(text: string): Promise<void> {
    this.cancel(); this.text = text; this.rows = []; this.objects = []; this.limits = {}; this.message = ''; this.active = -1;
    if (!this.valid) { this.message = 'search.tooShort'; return; }
    await this.run(this.version, 25);
  }
  /** Searches again for the same text, keeping the current results and limits until new ones arrive; a failure drops them. */
  async refresh(): Promise<void> {
    if (!this.valid) return;
    this.cancel(); await this.run(this.version, 25);
  }
  async more(object: string): Promise<void> {
    if (this.loading || !this.objects.some(o => o.name === object)) return;
    this.limits[object] = (this.limits[object] ?? 25) + 25;
    this.cancel(); await this.run(this.version, 25);
  }
  private async run(version: number, limit: number): Promise<void> {
    this.loading = true; this.message = '';
    try {
      const objects = await this.deps.objects();
      if (version !== this.version) return;
      this.objects = objects;
      if (!objects.length) return;
      const params = new URLSearchParams({ q: this.text });
      for (const o of objects.filter(o => this.inScope(o.name))) {
        params.append('sobject', o.name);
        params.set(`${o.name}.fields`, o.fields.join(','));
        params.set(`${o.name}.limit`, String(this.limits[o.name] ?? limit));
      }
      const result = await this.deps.request(`parameterizedSearch?${params}`) as { searchRecords: SearchRecord[] };
      if (version === this.version) this.rows = result.searchRecords;
    } catch (error) {
      // Never leave old results next to the error (a failed refresh or "Show more").
      if (version === this.version) this.rows = [];
      if (version === this.version) this.message = error instanceof ApiError && error.status === 400 && error.code === 'INVALID_SEARCH'
        ? 'search.tooShort' : limitCode(error) ?? 'search.failed';
    }
    finally { if (version === this.version) this.loading = false; }
  }
  key(key: string): string | undefined {
    if (key === 'Escape') { this.close(); return; }
    if (key === 'ArrowDown' || key === 'ArrowUp') {
      this.expanded = true;
      if (this.rows.length) this.active = (this.active + (key === 'ArrowDown' ? 1 : this.active < 0 ? 0 : -1) + this.rows.length) % this.rows.length;
    }
    if (key === 'Enter') {
      const row = this.expanded && this.active >= 0 ? this.rows[this.active] : undefined;
      const path = row ? recordPath(row) : this.valid ? `/search?${new URLSearchParams(this.query)}` : undefined;
      this.close(); return path;
    }
  }
  secondary(row: SearchRecord): string {
    const field = this.objects.find(o => o.name === row.attributes.type)?.secondary;
    return field ? String(row[field] ?? '') : '';
  }
}

export function handleSearchKey(event: Pick<KeyboardEvent, 'key' | 'isComposing' | 'preventDefault'>, state: Pick<SearchState, 'expanded' | 'key'>): string | undefined {
  if (event.isComposing || !['ArrowDown', 'ArrowUp', 'Enter', 'Escape'].includes(event.key)) return;
  if (event.key === 'Escape' && !state.expanded) return;
  event.preventDefault();
  return state.key(event.key);
}
