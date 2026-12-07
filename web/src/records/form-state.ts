import { api, ApiError, type Description, type Field, type RecordData } from '../api.ts';
import { describe, layouts } from './metadata.ts';
import { recordId, type ViewSection } from './layout.ts';
import { changedFields, fromApiValue, toApiValue, type ControlValue } from './fields.ts';
import { corporateCurrency, errorCode } from './record-data.ts';
import { parentPrefill, formSections } from './form.ts';
import { amountFromLines, entryOptions, isLineItem, lineItemInput, lineItemPrices, type LookupOption } from './line-item.ts';
import { announceAction } from '../app/announcements.ts';
import { createQuote } from './quote-sync.ts';
import { availableTypes, type RecordTypeInfo } from './record-type.ts';

export class FormState {
  recordTypeOptions: RecordTypeInfo[] = [];
  recordTypeId = '';
  get needsRecordType(): boolean { return this.recordTypeOptions.length > 1 && !this.recordTypeId; }
  object = ''; id = ''; description: Description | null = null;
  record: RecordData = {}; sections: ViewSection[] = [];
  values: Record<string, ControlValue> = {}; original: Record<string, ControlValue> = {};
  lookupOptions: Record<string, LookupOption[]> = {};
  fieldErrors: Record<string, string> = {};
  currency = 'USD'; loading = false; saving = false; error = ''; notFound = false;
  private version = 0; private entryVersion = 0;
  get errorCount(): number { return Object.keys(this.fieldErrors).length + (this.error ? 1 : 0); }
  get fields(): Field[] {
    const names = new Set(this.sections.flatMap(s => s.rows.flatMap(r => r.flatMap(i => i.fields))));
    return this.description?.fields.filter(f => names.has(f.name) && (this.id || f.name !== 'RecordTypeId')) ?? [];
  }
  writable(f: Field): boolean {
    if (this.object === 'Opportunity' && f.name === 'SyncedQuoteId') return false;
    if (f.name === 'Amount' && amountFromLines(this.object, this.record)) return false;
    return this.id ? f.updateable : f.createable;
  }
  get dirty(): boolean { return changedFields(this.fields.filter(f => this.writable(f)), this.original, this.values).length > 0; }
  cancel(): void { this.version++; }
  /** Takes a value the person entered in the form. */
  input(name: string, value: ControlValue): void {
    if (!isLineItem(this.object)) { this.values[name] = value; return; }
    lineItemInput(this.values, name, value, this.lookupOptions.PricebookEntryId ?? []);
    if (name === 'OpportunityId' || name === 'QuoteId') void this.loadEntries();
  }
  private productEntries() {
    const parent = this.object === 'QuoteLineItem' ? 'Quote' : 'Opportunity';
    return entryOptions(this.values[parent + 'Id'], parent).catch(() => []);
  }
  private async loadEntries(): Promise<void> {
    const version = this.version, entries = ++this.entryVersion;
    this.lookupOptions.PricebookEntryId = [];
    const options = await this.productEntries();
    if (version === this.version && entries === this.entryVersion) this.lookupOptions.PricebookEntryId = options;
  }
  async open(object: string, id = '', parent = ''): Promise<void> {
    const version = ++this.version;
    this.recordTypeOptions = []; this.recordTypeId = '';
    this.object = object; this.id = id; this.description = null; this.sections = []; this.record = {};
    this.values = {}; this.original = {}; this.lookupOptions = {}; this.fieldErrors = {};
    this.currency = 'USD'; this.error = ''; this.notFound = false; this.loading = true; this.saving = false;
    try {
      if (id && !recordId.test(id)) { this.notFound = true; return; }
      const [d, l, record, currency] = await Promise.all([
        describe(object), layouts(object), id ? api<RecordData>(`sobjects/${encodeURIComponent(object)}/${id}`) : Promise.resolve<RecordData>({}), corporateCurrency(),
      ]);
      if (version !== this.version) return;
      this.description = d; this.sections = formSections(l, d); this.record = record; this.currency = currency;
      this.recordTypeOptions = id ? [] : availableTypes(d);
      if (this.recordTypeOptions.length === 1) this.recordTypeId = this.recordTypeOptions[0].recordTypeId;
      const prefill = !id ? parentPrefill(parent, d) : null;
      for (const f of this.fields) {
        const defaultValue = f.defaultValue ?? (f.type === 'multipicklist'
          ? f.picklistValues?.filter(p => p.active && p.defaultValue).map(p => p.value).join(';')
          : f.picklistValues?.find(p => p.active && p.defaultValue)?.value);
        this.values[f.name] = fromApiValue(f, id ? record[f.name] : prefill?.[f.name] ?? defaultValue);
      }
      this.original = Object.fromEntries(Object.entries(this.values).map(([name, value]) => [name, Array.isArray(value) ? [...value] : value]));
      const options = await Promise.all(this.fields.filter(f => this.writable(f) && f.type === 'reference').map(async f => {
        if (isLineItem(object) && f.name === 'PricebookEntryId') return [f.name, await this.productEntries()] as const;
        const target = f.referenceTo?.[0];
        if (!target || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(target)) return [f.name, []] as const;
        try {
          const q = `SELECT Id,Name FROM ${target} ORDER BY Name LIMIT 200`;
          const result = await api<{ records: { Id: string; Name?: unknown }[] }>(`query?q=${encodeURIComponent(q)}`);
          return [f.name, result.records.map(r => ({ id: r.Id, name: String(r.Name ?? r.Id) }))] as const;
        } catch { return [f.name, []] as const; }
      }));
      if (version === this.version) this.lookupOptions = Object.fromEntries(options);
    } catch (e) {
      if (version !== this.version) return;
      if (e instanceof ApiError && e.status === 404) this.notFound = true;
      else this.error = errorCode(e);
    } finally { if (version === this.version) this.loading = false; }
  }
  async save(): Promise<string | null> {
    if (!this.description || this.loading || this.saving || this.needsRecordType) return null;
    const version = this.version;
    this.saving = true; this.error = ''; this.fieldErrors = {};
    try {
      const changed = new Set(changedFields(this.fields, this.original, this.values));
      const data: Record<string, unknown> = {};
      for (const f of this.fields) {
        if (!this.writable(f) || (this.id && !changed.has(f.name))) continue;
        const value = this.values[f.name] ?? '';
        // Omitting empty server-defaulted fields lets the server supply them.
        if (!this.id && f.defaultedOnCreate && (value === '' || (Array.isArray(value) && !value.length))) continue;
        data[f.name] = toApiValue(f, value);
      }
      if (!this.id && this.recordTypeId) data.RecordTypeId = this.recordTypeId;
      if (isLineItem(this.object)) lineItemPrices(data, this.fields.filter(f => this.writable(f)), this.values, changed);
      const result = this.object === 'Quote' && !this.id ? await createQuote(data)
        : await api<{ id: string } | undefined>(`sobjects/${encodeURIComponent(this.object)}${this.id ? '/' + this.id : ''}`, this.id ? 'PATCH' : 'POST', data);
      if (version !== this.version) return null;
      this.original = Object.fromEntries(Object.entries(this.values).map(([name, value]) => [name, Array.isArray(value) ? [...value] : value]));
      const id = this.id || result?.id || null;
      if (id) await announceAction('a11y.saved');
      return id;
    } catch (e) {
      if (version !== this.version) return null;
      if (errorCode(e) === 'INSUFFICIENT_ACCESS_OR_READONLY') {
        this.error = 'record.editDenied';
        await announceAction(this.error);
        return null;
      }
      const fields = e instanceof ApiError ? e.fields : [];
      const mapped = this.fields.filter(f => this.writable(f) && fields.includes(f.name));
      for (const f of mapped) this.fieldErrors[f.name] = errorCode(e);
      if (!mapped.length || fields.some(name => !mapped.some(f => f.name === name))) this.error = errorCode(e);
      return null;
    } finally { if (version === this.version) this.saving = false; }
  }
}
