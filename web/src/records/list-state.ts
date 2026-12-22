import { ApiError, api, type Description, type Field, type RecordData } from '../api.ts';
import { queryLocator } from './query-locator.ts';
import { errorCode } from './errors.ts';
import { describe, layouts } from './metadata.ts';
import { listColumns, listQuery } from './columns.ts';
import { ListViewState, orderRecent } from './list-view-state.ts';
import { loadViews, describeView, viewQuery } from './list-views.ts';
interface QueryPage { records: RecordData[]; nextRecordsUrl?: string }
export class ObjectListState {
  object = '';
  views = new ListViewState();
  private temporarySort = false;
  private recentIds: string[] | undefined;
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
  get isRecent(): boolean { return this.recentIds !== undefined || this.views.selected?.builtin === 'Recent'; }
  cancel(): void { this.version++; }
  async open(object: string): Promise<void> {
    const version = ++this.version;
    this.object = object;
    this.description = null;
    this.views = new ListViewState();
    this.recentIds = undefined;
    this.columns = [];
    this.rows = [];
    this.buffered = [];
    this.next = '';
    this.error = '';
    this.loading = true;
    try {
      const [d, l, views] = await Promise.all([describe(object), layouts(object), loadViews(object).catch(e => {
        // Setup objects have no saved views; retain their existing list page.
        if (e instanceof ApiError && e.status === 404) return null;
        throw e;
      })]);
      if (version !== this.version) return;
      this.description = d;
      this.columns = listColumns(d, l);
      this.sort = this.columns.find(f => f.sortable !== false)?.name ?? 'Id';
      this.direction = 'ASC';
      this.views.initialize(object, views);
      await this.configureView(version);
      if (version === this.version) await this.first(version);
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  async selectView(id: string): Promise<void> {
    this.views.select(this.object, id);
    const version = ++this.version;
    this.resetPage();
    this.loading = true;
    try {
      await this.configureView(version);
      if (version === this.version) await this.first(version);
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  async reloadViews(id?: string): Promise<void> {
    const version = ++this.version;
    this.resetPage();
    this.loading = true;
    try {
      const items = await loadViews(this.object);
      if (version !== this.version) return;
      this.views.initialize(this.object, items, id ?? this.views.selected?.id);
      if (this.views.selected) await this.selectView(this.views.selected.id);
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  // Reloads the first page for the current view, sort and direction, keeping
  // the rows on screen until the new page arrives. A failed reload drops them:
  // they may hold a record that was just deleted or changed.
  async refresh(): Promise<void> {
    if (!this.description) return this.object ? this.open(this.object) : undefined;
    const version = ++this.version;
    this.buffered = []; this.next = ''; this.error = '';
    this.loading = true;
    try { await this.first(version); }
    catch (e) { if (version === this.version) { this.rows = []; this.error = errorCode(e); } }
    finally { if (version === this.version) this.loading = false; }
  }
  private resetPage(): void {
    this.rows = []; this.buffered = []; this.next = ''; this.error = ''; this.recentIds = undefined;
  }
  private async configureView(version: number): Promise<void> {
    this.temporarySort = false;
    const view = this.views.selected;
    if (!view) return;
    const d = await describeView(this.object, view.id);
    if (version !== this.version) return;
    // Describe adds hidden system columns. Show only explicitly selected fields,
    // preserving the saved order (including Id when the user selected it).
    this.columns = view.columns.flatMap(name => {
      const c = d.columns.find(c => c.fieldNameOrPath === name);
      const f = this.description?.fields.find(f => f.name === name);
      return c && f ? [{ ...f, sortable: c.sortable }] : [];
    });
    this.sort = view.sortField;
    this.direction = view.sortDirection;
  }
  private async first(version: number): Promise<void> {
    let cols = this.columns.some(f => f.name === this.sort) ? this.columns : [...this.columns, { name: 'Id', type: 'id' } as Field];
    // Multi-currency orgs: amounts display in each row's own currency (Plan 54).
    if (cols.some(f => f.type === 'currency') && !cols.some(f => f.name === 'CurrencyIsoCode') && this.description?.fields.some(f => f.name === 'CurrencyIsoCode')) cols = [...cols, { name: 'CurrencyIsoCode', type: 'picklist' } as Field];
    const compiled = this.views.selected
      ? await viewQuery(this.object, this.views.selected.id, this.temporarySort ? this.sort : undefined, this.direction)
      : { query: listQuery(this.object, cols, this.sort, this.direction), recentIds: undefined };
    if (version !== this.version) return;
    this.recentIds = compiled.recentIds;
    const query = this.object === 'Contact'
      ? contactQuery(compiled.query, this.description?.fields ?? []) : compiled.query;
    const page = await api<QueryPage>(`query?q=${encodeURIComponent(query)}`);
    this.acceptPage(page, version);
    if (version !== this.version) return;
    if (this.recentIds !== undefined) {
      while (this.next) {
        await this.fetchPage(this.next, version);
        if (version !== this.version) return;
      }
      this.buffered = orderRecent(this.buffered, this.recentIds);
    }
    this.rows = this.buffered.splice(0, 50);
  }
  private async fetchPage(path: string, version: number): Promise<void> {
    const page = await api<QueryPage>(queryLocator(path));
    this.acceptPage(page, version);
  }
  private acceptPage(page: QueryPage, version: number): void {
    if (version !== this.version) return;
    this.buffered.push(...listRows(this.object, page.records, this.isRecent));
    this.next = page.nextRecordsUrl ?? '';
  }
  async more(): Promise<void> {
    if (this.loading || !this.hasMore) return;
    const version = this.version;
    this.loading = true;
    this.error = '';
    try {
      while ((this.recentIds !== undefined || this.buffered.length < 50) && this.next) {
        await this.fetchPage(this.next, version);
        if (version !== this.version) return;
      }
      if (this.recentIds !== undefined && !this.rows.length) this.buffered = orderRecent(this.buffered, this.recentIds);
      this.rows.push(...this.buffered.splice(0, 50));
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  async sortBy(name: string): Promise<void> {
    if (this.isRecent || !this.columns.some(f => f.name === name && f.sortable !== false)) return;
    const version = ++this.version;
    this.direction = this.sort === name && this.direction === 'ASC' ? 'DESC' : 'ASC';
    this.sort = name;
    this.temporarySort = true;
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
export function listRows(object: string, rows: RecordData[], recent: boolean) {
  return object === 'Contact' && recent ? rows.filter(r => !r.IsPersonAccount) : rows;
}
export function cell(object: string, row: RecordData, field: Field): { text: string; to?: string; person?: boolean } {
  if (field.type === 'reference') {
    const related = row[field.relationshipName ?? ''] as RecordData | null;
    if (!related) {
      const id = row[field.name];
      const target = field.referenceTo?.length === 1 ? field.referenceTo[0] : undefined;
      return id ? { text: String(id), ...(target ? { to: `/r/${encodeURIComponent(target)}/${encodeURIComponent(String(id))}` } : {}) } : { text: '—' };
    }
    const text = String(related.Name ?? '—');
    const attributes = related.attributes as { url?: string; type?: string } | undefined;
    const match = attributes?.url?.match(/^\/services\/data\/v[\d.]+\/sobjects\/([A-Za-z_][A-Za-z0-9_]*)\/([A-Za-z0-9]+)$/);
    const target = match?.[1] ?? attributes?.type ?? (field.referenceTo?.length === 1 ? field.referenceTo[0] : undefined);
    const id = match?.[2] ?? related.Id;
    return target && id ? { text, to: `/r/${encodeURIComponent(target)}/${encodeURIComponent(String(id))}` } : { text };
  }
  const text = String(row[field.name] ?? '—');
  if (object === 'Contact' && field.nameField && row.IsPersonAccount)
    return { text, person: true, to: row.AccountId ? '/r/Account/' + encodeURIComponent(String(row.AccountId)) : undefined };
  return field.nameField && row.Id ? { text, to: `/r/${encodeURIComponent(object)}/${encodeURIComponent(String(row.Id))}` } : { text };
}

// Inspect only the outer projection. A child query can select the same fields.
export function contactQuery(query: string, fields: Pick<Field, 'name'>[]) {
  if (!fields.some(f => f.name === 'IsPersonAccount')) return query;
  const missing = new Set(['IsPersonAccount', 'AccountId'].filter(n => fields.some(f => f.name === n)));
  let depth = 0;
  for (const match of query.matchAll(/'(?:\\.|[^'\\])*'|[()]|[\w.]+/g)) {
    const token = match[0];
    if (token === '(') depth++;
    else if (token === ')') depth--;
    else if (!depth) {
      if (token.toUpperCase() === 'FROM') {
        if (!missing.size) return query;
        const projection = query.slice(0, match.index).trimEnd();
        return projection + ',' + [...missing].join(',') + query.slice(projection.length);
      }
      for (const name of missing) if (name.toLowerCase() === token.toLowerCase()) missing.delete(name);
    }
  }
  return query;
}
