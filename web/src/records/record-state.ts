import { api, ApiError, type Description, type RecordData } from '../api.ts';
import { describe, layouts } from './metadata.ts';
import { sections, recordId, type ViewSection } from './layout.ts';
import { fieldPath } from './columns.ts';
import { corporateCurrency, readableRelated, errorCode, type StoredField, type ResolvedRelatedList } from './record-data.ts';
import { announceAction } from '../app/announcements.ts';
export class RecordState {
  object = ''; id = ''; description: Description | null = null;
  record: RecordData = {}; sections: ViewSection[] = []; related: ResolvedRelatedList[] = []; stored: StoredField[] = [];
  currency = 'USD'; loading = false; deleting = false; error = ''; notFound = false;
  private version = 0;
  cancel(): void { this.version++; }
  async open(object: string, id: string): Promise<void> {
    const version = ++this.version;
    this.object = object; this.id = id; this.description = null; this.record = {}; this.sections = []; this.related = []; this.stored = [];
    this.currency = 'USD'; this.error = ''; this.notFound = false; this.loading = true;
    try {
      if (!recordId.test(id)) { this.notFound = true; return; }
      const [d, l, record] = await Promise.all([describe(object), layouts(object), api<RecordData>(`sobjects/${encodeURIComponent(object)}/${id}`)]);
      const view = sections(l, 'detail');
      const visible = new Set(view.flatMap(s => s.rows.flatMap(r => r.flatMap(i => i.fields))));
      const lookups = d.fields.filter(f => visible.has(f.name) && f.type === 'reference' && f.relationshipName);
      const [related, parents] = await Promise.all([
        readableRelated(l.layouts[0]?.relatedLists ?? []),
        lookups.length ? api<{ records: RecordData[] }>(`query?q=${encodeURIComponent(`SELECT Id,${lookups.map(fieldPath).join(',')} FROM ${d.name} WHERE Id = '${id}'`)}`) : Promise.resolve({ records: [] }),
      ]);
      if (version !== this.version) return;
      this.description = d; this.record = { ...record, ...parents.records[0] }; this.sections = view;
      this.related = related;
      this.loading = false;
      // Optional decorations never block or fail the record itself.
      await Promise.all([
        api<{ storedFields: StoredField[] }>(`candidate/sobjects/${encodeURIComponent(object)}/storedFields`)
          .then(result => { if (version === this.version) this.stored = result.storedFields; }).catch(() => {}),
        corporateCurrency().then(currency => { if (version === this.version) this.currency = currency; }).catch(() => {}),
      ]);
    } catch (e) {
      if (version !== this.version) return;
      if (e instanceof ApiError && e.status === 404) this.notFound = true;
      else this.error = errorCode(e);
    } finally { if (version === this.version) this.loading = false; }
  }
  async remove(): Promise<boolean> {
    if (!this.description?.deletable || this.deleting) return false;
    const version = this.version;
    this.deleting = true; this.error = '';
    try {
      await api(`sobjects/${encodeURIComponent(this.object)}/${this.id}`, 'DELETE');
      if (version !== this.version) return false;
      await announceAction('a11y.deleted');
      return true;
    } catch (e) {
      if (version === this.version) {
        this.error = errorCode(e) === 'INSUFFICIENT_ACCESS_OR_READONLY' ? 'record.deleteDenied' : errorCode(e);
        if (this.error === 'record.deleteDenied') await announceAction(this.error);
      }
      return false;
    }
    finally { this.deleting = false; }
  }
}
