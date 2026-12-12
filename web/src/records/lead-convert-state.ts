import { api, type RecordData } from '../api.ts';
import { bootstrap } from '../session.ts';
import { limitCode } from './errors.ts';
import { describe } from './metadata.ts';
import type { LeadStatus } from './path-state.ts';
export interface LeadConvertRequest {
  convertedStatus: string; accountId: string; contactId: string; opportunityName: string;
  doNotCreateOpportunity: boolean; ownerId: string; overwriteLeadSource: boolean;
}
export interface LeadConvertResult { leadId: string; accountId: string; contactId: string; opportunityId: string | null }
export const leadPermissionsPath = 'candidate/leads/permissions';
export const leadStatusQuery = 'SELECT ApiName, MasterLabel, SortOrder, IsDefault, IsConverted FROM LeadStatus ORDER BY SortOrder';
export class LeadConvertState {
  leadId = ''; lead: RecordData = {}; accountName = ''; opportunityName = ''; ownerId = ''; convertedStatus = '';
  convertedStatuses: LeadStatus[] = []; doNotCreateOpportunity = false; overwriteLeadSource = false;
  leadUpdateable = false; convertLeads = false; accountCreateable = false; contactCreateable = false; opportunityCreateable = false;
  loading = false; loaded = false; saving = false; error = ''; result: LeadConvertResult | null = null;
  lookupOptions: Record<string, { id: string; name: string }[]> = {};
  private account = ''; private contact = ''; private version = 0; private snapshot = '';
  get accountId(): string { return this.account; }
  set accountId(value: string) { if (this.account !== value) this.contact = ''; this.account = value; }
  get contactId(): string { return this.contact; }
  set contactId(value: string) { this.contact = this.account ? value : ''; }
  private fingerprint(): string {
    return JSON.stringify([this.account, this.contact, this.overwriteLeadSource, this.doNotCreateOpportunity, this.opportunityName, this.convertedStatus, this.ownerId]);
  }
  get dirty(): boolean { return this.loaded && this.fingerprint() !== this.snapshot; }
  get canConvert(): boolean { return this.loaded && this.leadUpdateable && !this.lead.IsConverted && this.convertLeads && this.accountCreateable && this.contactCreateable; }
  get showOpportunity(): boolean { return this.opportunityCreateable && !this.doNotCreateOpportunity; }
  cancel(): void { this.version++; }
  async load(leadId: string): Promise<void> {
    const version = ++this.version;
    this.leadId = leadId; this.loaded = false; this.loading = true; this.saving = false; this.error = ''; this.result = null;
    this.lead = {}; this.accountId = ''; this.contactId = ''; this.lookupOptions = {};
    this.doNotCreateOpportunity = false; this.overwriteLeadSource = false;
    try {
      const [lead, statuses, permissions, account, contact, opportunity, user, leadDescription] = await Promise.all([
        api<RecordData>(`sobjects/Lead/${encodeURIComponent(leadId)}`),
        api<{ records: LeadStatus[] }>(`query?q=${encodeURIComponent(leadStatusQuery)}`),
        api<{ convertLeads: boolean }>(leadPermissionsPath), describe('Account'), describe('Contact'),
        describe('Opportunity').catch(() => null), bootstrap(), describe('Lead'),
      ]);
      if (version !== this.version) return;
      this.lead = lead; this.accountName = String(lead.Company ?? '');
      const nameLength = opportunity?.fields.find(f => f.name === 'Name')?.length;
      this.opportunityName = nameLength ? Array.from(this.accountName).slice(0, nameLength).join('') : this.accountName;
      this.leadUpdateable = !!leadDescription.updateable;
      this.ownerId = user?.id ?? ''; this.convertLeads = permissions.convertLeads;
      this.accountCreateable = !!account.createable; this.contactCreateable = !!contact.createable; this.opportunityCreateable = !!opportunity?.createable;
      this.convertedStatuses = statuses.records.filter(s => s.IsConverted && !leadDescription.fields.find(f => f.name === 'Status')?.picklistValues?.some(p => p.value === s.ApiName && !p.active)).sort((a, b) => (a.SortOrder ?? Infinity) - (b.SortOrder ?? Infinity));
      this.convertedStatus = this.convertedStatuses[0]?.ApiName ?? ''; this.loaded = true; this.snapshot = this.fingerprint();
      this.loading = false;
      // Lookup suggestions are optional, as in the normal record form; manual IDs remain available.
      await Promise.all(['Account', 'Contact', 'User'].map(async object => {
        try {
          const result = await api<{ records: { Id: string; Name?: unknown }[] }>(`query?q=${encodeURIComponent(`SELECT Id,Name FROM ${object} ORDER BY Name LIMIT 200`)}`);
          if (version === this.version) this.lookupOptions[object] = result.records.map(r => ({ id: r.Id, name: String(r.Name ?? r.Id) }));
        } catch { /* The conversion route authorizes submitted references. */ }
      }));
    } catch (e) { if (version === this.version) this.error = limitCode(e) ?? 'lead.unavailable'; }
    finally { if (version === this.version) this.loading = false; }
  }
  body(): LeadConvertRequest {
    return { convertedStatus: this.convertedStatus, accountId: this.accountId, contactId: this.accountId ? this.contactId : '',
      opportunityName: this.showOpportunity ? this.opportunityName : '', doNotCreateOpportunity: !this.showOpportunity,
      ownerId: this.ownerId, overwriteLeadSource: !!this.contactId && this.overwriteLeadSource };
  }
  async submit(): Promise<LeadConvertResult> {
    if (!this.canConvert || this.loading || this.saving || !this.convertedStatus) {
      this.error = 'lead.unavailable';
      throw new Error(this.error);
    }
    const version = this.version;
    this.saving = true; this.error = '';
    try {
      const result = await api<LeadConvertResult>(`candidate/leads/${encodeURIComponent(this.leadId)}/convert`, 'POST', this.body());
      if (version === this.version) { this.result = result; this.lead.IsConverted = true; }
      return result;
    } catch (e) { if (version === this.version) this.error = limitCode(e) ?? (e instanceof Error ? e.message : String(e)); throw e; }
    finally { if (version === this.version) this.saving = false; }
  }
}
