import { api, ApiError, type Description, type RecordData } from '../api.ts';
import { describe, layouts } from './metadata.ts';
import { sections, recordId, type ViewSection } from './layout.ts';
import { fieldPath } from './columns.ts';
import { corporateCurrency, readableRelated, errorCode, type StoredField, type ResolvedRelatedList } from './record-data.ts';
import { pathError, type Stage } from './path-state.ts';
import { announceAction } from '../app/announcements.ts';
export class RecordState {
  object = ''; id = ''; description: Description | null = null;
  record: RecordData = {}; sections: ViewSection[] = []; related: ResolvedRelatedList[] = []; stored: StoredField[] = [];
  currency = 'USD'; loading = false; deleting = false; error = ''; notFound = false;
  stages: Stage[] = []; stageError = ''; stageDialogOpen = false; savingStage = false; reloadKey = 0;
  get canEditStage(): boolean { return !!this.description?.updateable && !!this.description.fields.find(f => f.name === 'StageName')?.updateable; }
  get stageFocusTarget(): string { return String(this.record.StageName ?? ''); }
  // An IsConverted the user can't read counts as not converted: the server decides (D37-09).
  get converted(): boolean { return this.object === 'Lead' && this.record.IsConverted === true; }
  get canConvert(): boolean { return this.object === 'Lead' && !!this.description?.updateable && !this.converted; }
  openStageDialog(): void { this.stageError = ''; this.stageDialogOpen = true; }
  private version = 0;
  private viewRecorded = false;
  cancel(): void { this.version++; }
  async open(object: string, id: string): Promise<void> {
    this.viewRecorded = false;
    this.object = object; this.id = id; this.description = null; this.record = {}; this.sections = []; this.related = []; this.stored = [];
    this.stages = []; this.stageError = ''; this.stageDialogOpen = false;
    this.currency = 'USD';
    await this.refresh();
  }
  async refresh(): Promise<void> {
    const version = ++this.version;
    const { object, id } = this;
    this.error = ''; this.notFound = false; this.loading = true;
    try {
      if (!recordId.test(id)) { this.notFound = true; return; }
      const [d, l, record, stages] = await Promise.all([describe(object), layouts(object), api<RecordData>(`sobjects/${encodeURIComponent(object)}/${id}`),
        object === 'Opportunity' ? api<{ records: Stage[] }>(`query?q=${encodeURIComponent('SELECT ApiName, MasterLabel, SortOrder, IsActive, IsClosed, IsWon FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder')}`) : Promise.resolve({ records: [] }),
      ]);
      const view = sections(l, 'detail');
      const visible = new Set(view.flatMap(s => s.rows.flatMap(r => r.flatMap(i => i.fields))));
      const lookups = d.fields.filter(f => visible.has(f.name) && f.type === 'reference' && f.relationshipName);
      const [related, parents] = await Promise.all([
        readableRelated(l.layouts[0]?.relatedLists ?? []),
        lookups.length ? api<{ records: RecordData[] }>(`query?q=${encodeURIComponent(`SELECT Id,${lookups.map(fieldPath).join(',')} FROM ${d.name} WHERE Id = '${id}'`)}`) : Promise.resolve({ records: [] }),
      ]);
      if (version !== this.version) return;
      this.description = d; this.record = { ...record, ...parents.records[0] }; this.sections = view;
      this.related = related; this.stages = stages.records.filter(s => s.IsActive !== false); this.reloadKey++;
      this.loading = false;
      if (!this.viewRecorded && /^(?:[A-Za-z0-9]{15}|[A-Za-z0-9]{18})$/.test(id) && /^[A-Za-z_][A-Za-z0-9_]*$/.test(d.name)) {
        this.viewRecorded = true;
        void api(`query?q=${encodeURIComponent(`SELECT Id FROM ${d.name} WHERE Id = '${id}' FOR VIEW`)}`).catch(() => {});
      }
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
    } finally {
      if (version === this.version) {
        this.loading = false;
        if (!this.canEditStage || this.notFound || this.object !== 'Opportunity') this.stageDialogOpen = false;
      }
    }
  }
  async saveStage(stage: string): Promise<boolean> {
    if (this.object !== 'Opportunity' || !this.canEditStage || this.loading || this.savingStage || !this.stages.some(s => s.ApiName === stage)) return false;
    const version = this.version;
    this.savingStage = true; this.stageError = '';
    try {
      await api(`sobjects/Opportunity/${this.id}`, 'PATCH', { StageName: stage });
      if (version !== this.version) return false;
      await this.refresh();
      if (this.version !== version + 1) return false;
      await announceAction('a11y.saved');
      return true;
    } catch (e) {
      if (version !== this.version) return false;
      const message = pathError(errorCode(e));
      if (message === 'record.editDenied') {
        await this.refresh();
        if (this.version !== version + 1) return false;
        this.stageError = message;
        await announceAction(message);
      } else this.stageError = message;
      return false;
    } finally { this.savingStage = false; }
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
