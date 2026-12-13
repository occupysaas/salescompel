import { api, ApiError, type Description, type Field, type RecordData } from '../api.ts';
import { describe, layouts, type RelatedList } from './metadata.ts';
import { relatedQuery, recordId } from './layout.ts';
import { corporateCurrency, readableRelated, errorCode, type ResolvedRelatedList } from './record-data.ts';
import { queryLocator } from './query-locator.ts';
import { fieldPath } from './columns.ts';
export class RelatedState {
  object = ''; id = ''; relationship = ''; description: Description | null = null; related: RelatedList | null = null;
  columns: Field[] = []; rows: RecordData[] = []; currency = 'USD'; loading = false; error = ''; notFound = false;
  private buffered: RecordData[] = []; private next = ''; private version = 0; private limit = 0;
  private embedded: ResolvedRelatedList | null = null;
  private resolved: ResolvedRelatedList | null = null;
  get hasMore(): boolean { return !this.limit && (this.buffered.length > 0 || !!this.next); }
  cancel(): void { this.version++; }
  private reset(object: string, id: string, relationship: string, limit: number): number {
    const version = ++this.version;
    this.object = object; this.id = id; this.relationship = relationship; this.limit = limit;
    this.description = null; this.related = null; this.resolved = null; this.columns = []; this.rows = []; this.buffered = []; this.next = ''; this.currency = 'USD';
    this.loading = true; this.error = ''; this.notFound = false;
    return version;
  }
  async open(object: string, id: string, relationship: string, limit = 0): Promise<void> {
    const version = this.reset(object, id, relationship, limit);
    this.embedded = null;
    try {
      if (!recordId.test(id)) { this.notFound = true; return; }
      // Verify the parent through the same record endpoint as the detail page.
      const [l] = await Promise.all([layouts(object), api(`sobjects/${encodeURIComponent(object)}/${id}`)]);
      const allowed = await readableRelated((l.layouts[0]?.relatedLists ?? []).filter(rl => rl.name === relationship));
      const rl = allowed[0];
      if (!rl) { if (version === this.version) this.notFound = true; return; }
      const [d, currency] = await Promise.all([describe(rl.sobject), corporateCurrency()]);
      if (version !== this.version) return;
      this.currency = currency;
      await this.first(rl, d, id, limit, version);
    } catch (e) {
      if (version !== this.version) return;
      if (e instanceof ApiError && e.status === 404) this.notFound = true;
      else this.error = errorCode(e);
    } finally { if (version === this.version) this.loading = false; }
  }
  async openEmbedded(rl: ResolvedRelatedList, id: string, currency: string): Promise<void> {
    const limit = rl.limitRows || 5;
    const version = this.reset('', id, rl.name, limit);
    this.embedded = rl;
    this.currency = currency;
    try {
      if (!recordId.test(id)) { this.notFound = true; return; }
      await this.first(rl, rl.description, id, limit, version);
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
  private async first(rl: ResolvedRelatedList, d: Description, id: string, limit: number, version: number): Promise<void> {
    this.related = rl; this.resolved = rl; this.description = d;
    this.columns = rl.columnFields ?? rl.columns.map(c => ({ ...d.fields.find(f => f.name === c.name)!, label: c.label }));
    const paths = this.columns.filter(f => f.type === 'reference' && f.relationshipName).map(f => ({ name: fieldPath(f), label: f.label ?? f.name }));
    const q = relatedQuery({ ...rl, columns: [...rl.columns, ...paths] }, id, limit);
    await this.fetchPage(`query?q=${encodeURIComponent(q)}`, version);
    if (version === this.version) this.rows = this.buffered.splice(0, limit || 50);
  }
  async retry(): Promise<void> {
    if (this.hasMore) await this.more();
    else if (this.embedded) await this.openEmbedded(this.embedded, this.id, this.currency);
    else await this.open(this.object, this.id, this.relationship, this.limit);
  }
  // Reloads the first page in place: the rows on screen stay until the new ones arrive. A failed reload drops them.
  async refresh(): Promise<void> {
    const rl = this.resolved, d = this.description;
    if (!rl || !d) { await this.retry(); return; }
    const version = ++this.version;
    this.loading = true; this.error = '';
    try {
      this.buffered = []; this.next = '';
      await this.first(rl, d, this.id, this.limit, version);
    } catch (e) {
      // Never leave old rows next to an error: they may hold a record that was just deleted or changed.
      if (version === this.version) { this.rows = []; this.buffered = []; this.next = ''; this.error = errorCode(e); }
    }
    finally { if (version === this.version) this.loading = false; }
  }
  private async fetchPage(path: string, version: number): Promise<void> {
    const page = await api<{ records: RecordData[]; nextRecordsUrl?: string }>(path);
    if (version !== this.version) return;
    this.buffered.push(...page.records); this.next = page.nextRecordsUrl ?? '';
  }
  async more(): Promise<void> {
    if (this.loading || !this.hasMore) return;
    const version = this.version; this.loading = true; this.error = '';
    try {
      while (this.buffered.length < 50 && this.next) {
        await this.fetchPage(queryLocator(this.next), version);
        if (version !== this.version) return;
      }
      this.rows.push(...this.buffered.splice(0, 50));
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
}
