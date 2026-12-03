import { api, type RecordData } from '../api.ts';
import { sobjects, describe, layouts } from '../records/metadata.ts';
import { listColumns } from '../records/columns.ts';
export interface SearchObject { name: string; label: string; fields: string[]; secondary?: string }
export interface SearchRecord extends RecordData { Id: string; attributes: { type: string; url: string } }
interface Dependencies { objects: () => Promise<SearchObject[]>; request: (path: string) => Promise<unknown> }
export async function searchObjects(): Promise<SearchObject[]> {
  const objects = (await sobjects()).filter(o => o.searchable && o.queryable);
  return Promise.all(objects.map(async o => {
    const [d, l] = await Promise.all([describe(o.name), layouts(o.name)]);
    const columns = listColumns(d, l);
    const secondary = columns.find(f => f.name !== 'Name' && !f.nameField && f.name !== 'Id')?.name;
    const fields = ['Id', ...(d.fields.some(f => f.name === 'Name') ? ['Name'] : []), ...(secondary ? [secondary] : [])];
    return { name: o.name, label: o.labelPlural, fields, secondary };
  }));
}
export function recordPath(row: SearchRecord): string {
  return `/r/${encodeURIComponent(row.attributes.type)}/${encodeURIComponent(row.Id)}`;
}
export class SearchState {
  text = ''; rows: SearchRecord[] = []; objects: SearchObject[] = [];
  loading = false; message = ''; expanded = false; active = -1;
  limits: Record<string, number> = {};
  private version = 0;
  private timer?: ReturnType<typeof setTimeout>;
  private deps: Dependencies;
  constructor(deps: Dependencies = { objects: searchObjects, request: api }) { this.deps = deps; }
  get valid(): boolean { return this.text.replaceAll('*', '').trim().length >= 2; }
  get activeId(): string | undefined { return this.expanded && this.active >= 0 && this.rows[this.active] ? `global-search-option-${this.active}` : undefined; }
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
      const rows = await this.deps.request('recent?limit=10') as SearchRecord[];
      if (version === this.version) this.rows = rows;
    } catch { if (version === this.version) this.message = 'search.failed'; }
    finally { if (version === this.version) this.loading = false; }
  }
  async search(text: string): Promise<void> {
    this.cancel(); this.text = text; this.rows = []; this.objects = []; this.limits = {}; this.message = ''; this.active = -1;
    if (!this.valid) { this.message = 'search.tooShort'; return; }
    await this.run(this.version, 25);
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
      for (const o of objects) {
        params.append('sobject', o.name);
        params.set(`${o.name}.fields`, o.fields.join(','));
        params.set(`${o.name}.limit`, String(this.limits[o.name] ?? limit));
      }
      const result = await this.deps.request(`parameterizedSearch?${params}`) as { searchRecords: SearchRecord[] };
      if (version === this.version) this.rows = result.searchRecords;
    } catch { if (version === this.version) this.message = 'search.failed'; }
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
      const path = row ? recordPath(row) : this.valid ? `/search?q=${encodeURIComponent(this.text)}` : undefined;
      this.close(); return path;
    }
  }
  secondary(row: SearchRecord): string {
    const field = this.objects.find(o => o.name === row.attributes.type)?.secondary;
    return field ? String(row[field] ?? '') : '';
  }
}
