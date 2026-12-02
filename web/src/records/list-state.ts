import { api, ApiError, type Description, type Field, type RecordData } from '../api.ts';
import { describe, layouts } from './metadata.ts';
import { listColumns, listQuery } from './columns.ts';
interface QueryPage { records: RecordData[]; nextRecordsUrl?: string }
export class ObjectListState {
  object = '';
  description: Description | null = null;
  columns: Field[] = [];
  rows: RecordData[] = [];
  sort = '';
  direction: 'ASC' | 'DESC' = 'ASC';
  loading = false;
  error = '';
  private buffered: RecordData[] = [];
  private next = '';
  private version = 0;
  get hasMore(): boolean { return this.buffered.length > 0 || !!this.next; }
  cancel(): void { this.version++; }
  async open(object: string): Promise<void> {
    const version = ++this.version;
    this.object = object;
    this.description = null;
    this.columns = [];
    this.rows = [];
    this.buffered = [];
    this.next = '';
    this.error = '';
    this.loading = true;
    try {
      const [d, l] = await Promise.all([describe(object), layouts(object)]);
      if (version !== this.version) return;
      this.description = d;
      this.columns = listColumns(d, l);
      this.sort = this.columns.find(f => f.sortable !== false)?.name ?? 'Id';
      this.direction = 'ASC';
      await this.first(version);
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  private async first(version: number): Promise<void> {
    const cols = this.columns.some(f => f.name === this.sort) ? this.columns : [...this.columns, { name: 'Id', type: 'id' } as Field];
    const query = listQuery(this.object, cols, this.sort, this.direction);
    const page = await api<QueryPage>(`query?q=${encodeURIComponent(query)}`);
    this.acceptPage(page, version);
    if (version === this.version) this.rows = this.buffered.splice(0, 50);
  }
  private async fetchPage(path: string, version: number): Promise<void> {
    // Reject ambiguous raw paths before URL parsing can normalize traversal.
    if (/[\\%\s]/.test(path) || path.includes('..') || /(^|\/)\.(\/|$)/.test(path) || path.startsWith('//')) throw new Error('INVALID_LOCATOR');
    const url = new URL(path, location.origin);
    const match = url.pathname.match(/^\/services\/data\/v\d+\.\d+\/query\/([A-Za-z0-9-]+)$/);
    if (url.origin !== location.origin || !match || url.search || url.hash || url.username || url.password) throw new Error('INVALID_LOCATOR');
    const page = await api<QueryPage>(`query/${match[1]}`);
    this.acceptPage(page, version);
  }
  private acceptPage(page: QueryPage, version: number): void {
    if (version !== this.version) return;
    this.buffered.push(...page.records);
    this.next = page.nextRecordsUrl ?? '';
  }
  async more(): Promise<void> {
    if (this.loading || !this.hasMore) return;
    const version = this.version;
    this.loading = true;
    this.error = '';
    try {
      while (this.buffered.length < 50 && this.next) {
        await this.fetchPage(this.next, version);
        if (version !== this.version) return;
      }
      this.rows.push(...this.buffered.splice(0, 50));
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  async sortBy(name: string): Promise<void> {
    if (!this.columns.some(f => f.name === name && f.sortable !== false)) return;
    const version = ++this.version;
    this.direction = this.sort === name && this.direction === 'ASC' ? 'DESC' : 'ASC';
    this.sort = name;
    this.rows = [];
    this.buffered = [];
    this.next = '';
    this.error = '';
    this.loading = true;
    try { await this.first(version); }
    catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
}
function errorCode(error: unknown): string { return error instanceof ApiError ? error.code : 'REQUEST_FAILED'; }
export function cell(object: string, row: RecordData, field: Field): { text: string; to?: string } {
  if (field.type === 'reference') {
    const related = row[field.relationshipName ?? ''] as RecordData | null;
    if (!related) return { text: '—' };
    const text = String(related.Name ?? '—');
    const attributes = related.attributes as { url?: string; type?: string } | undefined;
    const match = attributes?.url?.match(/^\/services\/data\/v[\d.]+\/sobjects\/([A-Za-z_][A-Za-z0-9_]*)\/([A-Za-z0-9]+)$/);
    const target = match?.[1] ?? attributes?.type ?? (field.referenceTo?.length === 1 ? field.referenceTo[0] : undefined);
    const id = match?.[2] ?? related.Id;
    return target && id ? { text, to: `/r/${encodeURIComponent(target)}/${encodeURIComponent(String(id))}` } : { text };
  }
  const text = String(row[field.name] ?? '—');
  return field.nameField && row.Id ? { text, to: `/r/${encodeURIComponent(object)}/${encodeURIComponent(String(row.Id))}` } : { text };
}
