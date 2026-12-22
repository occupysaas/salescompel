import { api, ApiError, type Description, type RecordData } from '../api.ts';
import { describe, layouts } from './metadata.ts';
import { accountSections } from './person-account.ts';
import { sections, recordId, type ViewSection } from './layout.ts';
import { fieldPath } from './columns.ts';
import { corporateCurrency, readableRelated, errorCode, type StoredField, type RollupInfo, type ResolvedRelatedList } from './record-data.ts';
import { leadPermissionsPath, leadStatusQuery } from './lead-convert-state.ts';
import { pathError, type LeadStatus, type Stage } from './path-state.ts';
import { announceAction } from '../app/announcements.ts';
export class RecordState {
  object = ''; id = ''; description: Description | null = null;
  record: RecordData = {}; sections: ViewSection[] = []; related: ResolvedRelatedList[] = []; stored: StoredField[] = []; calculating: string[] = [];
  currency = 'USD'; loading = false; deleting = false; error = ''; notFound = false;
  // A person account's person contact, for its bounce fields (Plan 80, G80-29); null otherwise.
  personContact: RecordData | null = null;
  statuses: LeadStatus[] = []; convertLeads = false; accountCreateable = false; contactCreateable = false;
  get convertedLead(): boolean { return this.object === 'Lead' && this.record.IsConverted === true; }
  get canConvert(): boolean { return this.object === 'Lead' && !!this.description?.updateable && !this.convertedLead && this.convertLeads && this.accountCreateable && this.contactCreateable; }
  get statusField(): string { return this.object === 'Lead' ? 'Status' : 'StageName'; }
  stages: Stage[] = []; stageError = ''; stageDialogOpen = false; savingStage = false; reloadKey = 0;
  get canEditStage(): boolean { return !this.convertedLead && !!this.description?.updateable && !!this.description.fields.find(f => f.name === this.statusField)?.updateable; }
  get stageFocusTarget(): string { return String(this.record[this.statusField] ?? ''); }
  openStageDialog(): void { this.stageError = ''; this.stageDialogOpen = true; }
  private version = 0;
  private viewRecorded = false;
  cancel(): void { this.version++; }
  async open(object: string, id: string): Promise<void> {
    this.viewRecorded = false;
    this.object = object; this.id = id; this.description = null; this.record = {}; this.sections = []; this.related = []; this.stored = []; this.calculating = []; this.personContact = null;
    this.statuses = []; this.convertLeads = false; this.accountCreateable = false; this.contactCreateable = false;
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
      const [d, l, record, stages, statuses, capabilities] = await Promise.all([describe(object), layouts(object), api<RecordData>(`sobjects/${encodeURIComponent(object)}/${id}`),
        object === 'Opportunity' ? api<{ records: Stage[] }>(`query?q=${encodeURIComponent('SELECT ApiName, MasterLabel, SortOrder, IsActive, IsClosed, IsWon FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder')}`) : Promise.resolve({ records: [] }),
        object === 'Lead' ? api<{ records: LeadStatus[] }>(`query?q=${encodeURIComponent(leadStatusQuery)}`) : Promise.resolve({ records: [] }),
        object === 'Lead' ? Promise.all([api<{ convertLeads: boolean }>(leadPermissionsPath), describe('Account'), describe('Contact')]).catch(() => null) : Promise.resolve(null),
      ]);
      if (version !== this.version) return;
      if (object === 'Contact' && record.IsPersonAccount) {
        this.record = record;
        this.notFound = !record.AccountId;
        this.loading = false;
        return;
      }
      const base = sections(l, 'detail');
      const view = object === 'Account' ? accountSections(base, d.fields, !!record.IsPersonAccount) : base;
      const lists = l.layouts[0]?.relatedLists ?? [];
      const contactLayout = object === 'Account' && record.PersonContactId ? await layouts('Contact').catch(() => null) : null;
      const history = contactLayout?.layouts[0]?.relatedLists?.filter(rl =>
        rl.field === 'ContactId' && ['CampaignMember', 'OpportunityContactRole'].includes(rl.sobject)
        && !lists.some(item => item.name === rl.name)) ?? [];
      const visible = new Set(view.flatMap(s => s.rows.flatMap(r => r.flatMap(i => i.fields))));
      const lookups = d.fields.filter(f => visible.has(f.name) && f.type === 'reference' && f.relationshipName);
      const paths = lookups.flatMap(f => (object === 'Task' || object === 'Event') && ['WhoId', 'WhatId'].includes(f.name)
        ? [fieldPath(f), `${f.relationshipName}.Type`] : [fieldPath(f)]);
      const [related, parents] = await Promise.all([
        readableRelated([...lists, ...history]),
        lookups.length ? api<{ records: RecordData[] }>(`query?q=${encodeURIComponent(`SELECT Id,${paths.join(',')} FROM ${d.name} WHERE Id = '${id}'`)}`) : Promise.resolve({ records: [] }),
      ]);
      if (version !== this.version) return;
      this.description = d; this.record = { ...record, ...parents.records[0] }; this.sections = view;
      this.statuses = statuses.records.filter(s => s.IsActive !== false && !d.fields.find(f => f.name === 'Status')?.picklistValues?.some(p => p.value === s.ApiName && !p.active));
      this.convertLeads = capabilities?.[0].convertLeads ?? false; this.accountCreateable = !!capabilities?.[1].createable; this.contactCreateable = !!capabilities?.[2].createable;
      this.related = related; this.stages = stages.records.filter(s => s.IsActive !== false); this.reloadKey++;
      this.loading = false;
      if (!this.viewRecorded && /^(?:[A-Za-z0-9]{15}|[A-Za-z0-9]{18})$/.test(id) && /^[A-Za-z_][A-Za-z0-9_]*$/.test(d.name)) {
        this.viewRecorded = true;
        void api(`query?q=${encodeURIComponent(`SELECT Id FROM ${d.name} WHERE Id = '${id}' FOR VIEW`)}`).catch(() => {});
      }
      // Optional decorations never block or fail the record itself.
      const personContact = object === 'Account' && typeof record.PersonContactId === 'string' && recordId.test(record.PersonContactId) ? record.PersonContactId : '';
      if (!personContact) this.personContact = null;
      await Promise.all([
        personContact ? api<{ records: RecordData[] }>(`query?q=${encodeURIComponent(`SELECT Id, Email, EmailBouncedDate, EmailBouncedReason FROM Contact WHERE Id = '${personContact}'`)}`)
          .then(result => { if (version === this.version) this.personContact = result.records[0] ?? null; })
          .catch(() => { if (version === this.version) this.personContact = null; }) : Promise.resolve(),
        api<{ storedFields: StoredField[] }>(`candidate/sobjects/${encodeURIComponent(object)}/storedFields`)
          .then(result => { if (version === this.version) this.stored = result.storedFields; }).catch(() => {}),
        api<{ rollups: RollupInfo[] }>(`candidate/sobjects/${encodeURIComponent(object)}/rollups`)
          .then(result => { if (version === this.version) this.calculating = (result.rollups ?? []).filter(r => r.status === 'calculating').map(r => r.name); })
          .catch(() => { if (version === this.version) this.calculating = []; }),
        corporateCurrency().then(currency => { if (version === this.version) this.currency = currency; }).catch(() => {}),
      ]);
    } catch (e) {
      if (version !== this.version) return;
      if (e instanceof ApiError && e.status === 404) this.notFound = true;
      else this.error = errorCode(e);
      // A failed reload (as after a save) must not leave the old record on screen with its actions.
      this.description = null; this.record = {}; this.personContact = null;
    } finally {
      if (version === this.version) {
        this.loading = false;
        if (!this.canEditStage || this.notFound || this.object !== 'Opportunity') this.stageDialogOpen = false;
      }
    }
  }
  async saveStage(stage: string): Promise<boolean> {
    if (!['Opportunity', 'Lead'].includes(this.object) || !this.canEditStage || this.loading || this.savingStage || !(this.object === 'Lead' ? this.statuses.filter(s => !s.IsConverted) : this.stages).some(s => s.ApiName === stage)) return false;
    const version = this.version;
    this.savingStage = true; this.stageError = '';
    try {
      await api(`sobjects/${this.object}/${this.id}`, 'PATCH', { [this.statusField]: stage });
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
