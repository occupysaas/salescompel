import { api, ApiError, type PicklistValue } from '../api.ts';
import { errorCode } from './errors.ts';
interface Choice { id: string; name: string }
const inputs = ['convertedStatus', 'accountId', 'contactId', 'opportunityName'];
async function query<T>(q: string): Promise<T[]> {
  return (await api<{ records: T[] }>(`query?q=${encodeURIComponent(q)}`)).records;
}
// A failed lookup only loses the suggestions: an ID can still be typed.
async function choices(q: string): Promise<Choice[]> {
  try { return (await query<{ Id: string; Name?: unknown }>(q)).map(r => ({ id: r.Id, name: String(r.Name ?? r.Id) })); }
  catch { return []; }
}
export class ConvertState {
  id = ''; company = ''; name = '';
  dialogOpen = false; loading = false; saving = false; converted = false;
  error = ''; fieldErrors: Record<string, string> = {};
  status = ''; existingAccount = false; accountId = ''; existingContact = false; contactId = '';
  createOpportunity = true; opportunityName = '';
  statuses: PicklistValue[] = []; accounts: Choice[] = []; contacts: Choice[] = [];
  private version = 0;
  // Without a name the server uses the company name, and Opportunity.Name holds 120 characters.
  get nameRequired(): boolean { return this.createOpportunity && [...this.company].length > 120; }
  // A submit() whose answer is dropped no longer ends saving itself.
  cancel(): void { this.version++; this.saving = false; }
  close(): void {
    this.dialogOpen = false;
    // After a conversion the record page still has to say why the dialog is gone.
    if (!this.converted) { this.error = ''; this.fieldErrors = {}; }
  }
  async open(lead: { id: string; company: string; name: string; labels?: { value: string; label: string }[] }): Promise<void> {
    const version = ++this.version;
    this.id = lead.id; this.company = lead.company; this.name = lead.name;
    this.dialogOpen = true; this.loading = true; this.saving = false; this.converted = false;
    this.error = ''; this.fieldErrors = {};
    this.status = ''; this.existingAccount = false; this.accountId = ''; this.existingContact = false; this.contactId = '';
    this.createOpportunity = true; this.opportunityName = '';
    this.statuses = []; this.accounts = []; this.contacts = [];
    const accounts = choices('SELECT Id,Name FROM Account ORDER BY Name LIMIT 200');
    try {
      const statuses = await query<{ ApiName: string; MasterLabel: string }>('SELECT ApiName,MasterLabel FROM LeadStatus WHERE IsConverted = true ORDER BY SortOrder');
      if (version !== this.version) return;
      this.statuses = statuses.map(s => ({ active: true, defaultValue: false, value: s.ApiName, label: lead.labels?.find(l => l.value === s.ApiName)?.label ?? s.MasterLabel }));
      this.status = this.statuses[0]?.value ?? '';
    } catch (e) {
      // The record page must not show this after the user has closed the dialog.
      if (version === this.version && this.dialogOpen) this.error = errorCode(e);
    }
    const found = await accounts;
    if (version !== this.version) return;
    this.accounts = found; this.loading = false;
  }
  setExistingAccount(existing: boolean): void {
    this.existingAccount = existing;
    // A contact can only be named together with its account.
    if (!existing) this.existingContact = false;
  }
  async chooseAccount(value: string): Promise<void> {
    if (value !== this.accountId) { this.contactId = ''; this.contacts = []; }
    this.accountId = value;
    // Only a plain ID may become part of the query.
    if (!/^([A-Za-z0-9]{15}|[A-Za-z0-9]{18})$/.test(value)) return;
    const version = this.version;
    const contacts = await choices(`SELECT Id,Name FROM Contact WHERE AccountId = '${value}' ORDER BY Name LIMIT 200`);
    if (version === this.version && value === this.accountId) this.contacts = contacts;
  }
  /** Converts the lead. Returns the account to open, or '' if there is none to show; `converted` tells a conversion from a refusal. */
  async submit(): Promise<string> {
    if (this.loading || this.saving || !this.status) return '';
    const version = this.version;
    this.saving = true; this.error = ''; this.fieldErrors = {};
    try {
      // Undefined members are not sent. An empty ID is: the server refuses it, so a missing choice never creates a record.
      const { accountId } = await api<{ accountId: string }>(`candidate/leads/${this.id}/convert`, 'POST', {
        convertedStatus: this.status,
        accountId: this.existingAccount ? this.accountId : undefined,
        contactId: this.existingAccount && this.existingContact ? this.contactId : undefined,
        opportunityName: (this.createOpportunity && this.opportunityName.trim()) || undefined,
        doNotCreateOpportunity: this.createOpportunity ? undefined : true,
      });
      // New records belong to the lead's owner, so this user may not see the account.
      const readable = await api(`sobjects/Account/${accountId}`).then(() => true, () => false);
      if (version !== this.version) return '';
      this.converted = true;
      return readable ? accountId : '';
    } catch (e) {
      if (version !== this.version) return '';
      const code = errorCode(e);
      if (code === 'CANNOT_UPDATE_CONVERTED_LEAD') { this.converted = true; this.error = 'convert.already'; }
      else if (code === 'INSUFFICIENT_ACCESS_OR_READONLY') this.error = 'convert.denied';
      else {
        const fields = e instanceof ApiError ? e.fields.filter(name => inputs.includes(name)) : [];
        for (const name of fields) this.fieldErrors[name] = code;
        // The browser may have closed the dialog meanwhile. Then only the record page can show it.
        if (!fields.length || !this.dialogOpen) this.error = code;
      }
      return '';
    } finally { if (version === this.version) this.saving = false; }
  }
}
