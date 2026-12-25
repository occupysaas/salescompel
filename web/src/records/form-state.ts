import { lookupOptions } from './lookup-options.ts';
import { api, ApiError, type Description, type DuplicateWarning, type Field, type RecordData } from '../api.ts';
import { describe, layouts } from './metadata.ts';
import { recordId, type ViewSection } from './layout.ts';
import { changedFields, fromApiValue, toApiValue, type ControlValue } from './fields.ts';
import { corporateCurrency, errorCode } from './record-data.ts';
import { parentPrefill, formSections } from './form.ts';
import { amountFromLines, entryOptions, isLineItem, lineItemInput, lineItemPrices, type LookupOption } from './line-item.ts';
import { announceAction } from '../app/announcements.ts';
import { createQuote } from './quote-sync.ts';
import { accountSections, personAccountPath, personField } from './person-account.ts';
import { isPersonType, availableTypes, type RecordTypeInfo } from './record-type.ts';

/** Whether the Lead form offers to run the active assignment rule on save, and whether the box starts checked. */
export interface AssignBox { show: boolean; default: boolean }
/** Reads the Lead form's assignment checkbox; any failure means the box isn't offered. */
async function readAssignBox(): Promise<AssignBox | null> {
  try {
    const box = await api<Partial<AssignBox> | null>('candidate/assignmentRules/checkbox');
    return typeof box?.show === 'boolean' ? { show: box.show, default: box.default === true } : null;
  } catch { return null; }
}

/** A person whose Email changes loses the old address's bounce mark, when this user may blank both fields (D80-12). */
function clearBounceOnNewEmail(object: string, description: Description, data: Record<string, unknown>): void {
  if (object !== 'Contact' && object !== 'Lead') return;
  const names = ['EmailBouncedDate', 'EmailBouncedReason'];
  if (!names.every(name => description.fields.some(f => f.name === name && f.updateable))) return;
  for (const name of names) if (!(name in data)) data[name] = null;
}

export class FormState {
  recordTypeOptions: RecordTypeInfo[] = [];
  recordTypeId = '';
  get needsRecordType(): boolean { return this.recordTypeOptions.length > 1 && !this.recordTypeId; }
  object = ''; id = ''; description: Description | null = null;
  record: RecordData = {}; private baseSections: ViewSection[] = [];
  get person() {
    return this.object === 'Account' && (this.id ? this.record.IsPersonAccount === true :
      isPersonType(this.recordTypeOptions.find(t => t.recordTypeId === this.recordTypeId)));
  }
  get sections() {
    if (this.object !== 'Account' || !this.description) return this.baseSections;
    return accountSections(this.baseSections, this.description.fields, this.person, true);
  }
  values: Record<string, ControlValue> = {}; original: Record<string, ControlValue> = {};
  lookupTargets: Record<string, string> = {};
  lookupOptions: Record<string, LookupOption[]> = {};
  fieldErrors: Record<string, string> = {};
  /** What a duplicate rule found on the last save, until the next save. */
  duplicates?: DuplicateWarning;
  currency = 'USD'; loading = false; saving = false; error = ''; notFound = false;
  /** Lead only: the assignment checkbox the server offers (null when none), and whether it is checked. */
  assignBox: AssignBox | null = null; assign = false;
  private createDefaults: Record<string, string> = {};
  /** Fields pre-filled from a default-value formula: clearing one saves null (Plan 64). */
  private formulaDefaults = new Set<string>();
  private version = 0; private entryVersion = 0;
  get errorCount(): number { return Object.keys(this.fieldErrors).length + (this.error ? 1 : 0); }
  get fields(): Field[] {
    // Initialize defaults and lookups for both choices before the picker opens.
    const sections = this.needsRecordType && this.object === 'Account' && this.description
      ? [...this.sections, ...accountSections([], this.description.fields, true, true)] : this.sections;
    const names = new Set(sections.flatMap(s => s.rows.flatMap(r => r.flatMap(i => i.fields))));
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
  async open(object: string, id = '', parent = '', defaults: Record<string, string> = {}): Promise<void> {
    const version = ++this.version;
    this.recordTypeOptions = []; this.recordTypeId = '';
    this.object = object; this.id = id; this.description = null; this.baseSections = []; this.record = {};
    this.lookupTargets = {}; this.values = {}; this.original = {}; this.lookupOptions = {}; this.fieldErrors = {}; this.formulaDefaults = new Set();
    this.currency = 'USD'; this.error = ''; this.notFound = false; this.loading = true; this.saving = false;
    this.assignBox = null; this.assign = false;
    try {
      if (id && !recordId.test(id)) { this.notFound = true; return; }
      const [d, l, record, currency, evaluated, box] = await Promise.all([
        describe(object), layouts(object), id ? api<RecordData>(`sobjects/${encodeURIComponent(object)}/${id}`) : Promise.resolve<RecordData>({}), corporateCurrency(),
        // A new record pre-fills its default-value formulas, evaluated for this user now. Without
        // them the form still opens: a field left empty is omitted and the server applies its default.
        id ? Promise.resolve<RecordData>({}) : api<{ defaultValues: RecordData }>(`candidate/sobjects/${encodeURIComponent(object)}/defaultValues`)
          .then(r => r?.defaultValues ?? {}).catch(() => ({}) as RecordData),
        object === 'Lead' ? readAssignBox() : Promise.resolve(null),
      ]);
      if (version !== this.version) return;
      if (personAccountPath(object, record)) { this.record = record; return; }
      if (object === 'Contact' && record.IsPersonAccount) { this.notFound = true; return; }
      this.description = d; this.baseSections = formSections(l, d); this.record = record; this.currency = currency;
      this.assignBox = box; this.assign = box?.show === true && box.default;
      this.recordTypeOptions = id ? [] : availableTypes(d);
      if (this.recordTypeOptions.length === 1) this.recordTypeId = this.recordTypeOptions[0].recordTypeId;
      // Keep action defaults for createable fields omitted by the edit layout.
      const visible = new Set(this.fields.map(f => f.name));
      this.createDefaults = Object.fromEntries(Object.entries(defaults).filter(([key]) =>
        !visible.has(key) && d.fields.some(f => f.name === key && f.createable)));

      const prefill = !id ? parentPrefill(parent, d) : null;
      this.formulaDefaults = new Set(this.fields.filter(f => f.defaultValueFormula && evaluated[f.name] != null).map(f => f.name));
      for (const f of this.fields) {
        const formulaValue = this.formulaDefaults.has(f.name) ? evaluated[f.name] : undefined;
        const defaultValue = formulaValue ?? f.defaultValue ?? (f.type === 'multipicklist'
          ? f.picklistValues?.filter(p => p.active && p.defaultValue).map(p => p.value).join(';')
          : f.picklistValues?.find(p => p.active && p.defaultValue)?.value);
        this.values[f.name] = fromApiValue(f, id ? record[f.name] : defaults[f.name] ?? prefill?.[f.name] ?? defaultValue);
      }
      this.original = Object.fromEntries(Object.entries(this.values).map(([name, value]) => [name, Array.isArray(value) ? [...value] : value]));
      if (id && (object === 'Task' || object === 'Event')) {
        const relationships = ['Who', 'What'].filter(key => record[key + 'Id'] && d.fields.some(f => f.relationshipName === key));
        if (relationships.length) {
          const q = `SELECT ${relationships.map(key => key + '.Type').join(',')} FROM ${object} WHERE Id = '${id}'`;
          const page = await api<{ records: RecordData[] }>(`query?q=${encodeURIComponent(q)}`);
          if (version !== this.version) return;
          for (const key of relationships) {
            const type = (page.records[0]?.[key] as RecordData | null)?.Type;
            if (typeof type === 'string') this.lookupTargets[key + 'Id'] = type;
          }
        }
      }
      const options = await Promise.all(this.fields.filter(f => this.writable(f) && f.type === 'reference' && (f.referenceTo?.length ?? 0) <= 1).map(async f => {
        if (isLineItem(object) && f.name === 'PricebookEntryId') return [f.name, await this.productEntries()] as const;
        const target = f.referenceTo?.[0];
        return [f.name, await lookupOptions(target)] as const;
      }));
      if (version === this.version) this.lookupOptions = Object.fromEntries(options);
    } catch (e) {
      if (version !== this.version) return;
      if (e instanceof ApiError && e.status === 404) this.notFound = true;
      else this.error = errorCode(e);
    } finally { if (version === this.version) this.loading = false; }
  }
  /**
   * Saves the record. A duplicate rule may refuse it: `duplicates` then holds
   * what it found, and save(true) sends the record again with the alert accepted.
   */
  async save(allowDuplicates = false): Promise<string | null> {
    if (!this.description || this.loading || this.saving || this.needsRecordType) return null;
    const version = this.version;
    this.saving = true; this.error = ''; this.fieldErrors = {}; this.duplicates = undefined;
    try {
      const changed = new Set(changedFields(this.fields, this.original, this.values));
      const data: Record<string, unknown> = this.id ? {} : { ...this.createDefaults };
      for (const f of this.fields) {
        if (!this.writable(f) || (this.id && !changed.has(f.name))) continue;
        const value = this.values[f.name] ?? '';
        // Omitting empty server-defaulted fields lets the server supply them; a pre-filled
        // default the user cleared is sent as null, so the server keeps it blank.
        if (!this.id && f.defaultedOnCreate && !this.formulaDefaults.has(f.name) && (value === '' || (Array.isArray(value) && !value.length))) continue;
        data[f.name] = toApiValue(f, value);
      }
      if (this.object === 'Account') {
        if (this.person) delete data.Name;
        else for (const name of Object.keys(data)) if (personField(name)) delete data[name];
      }
      if (!this.id && this.recordTypeId) data.RecordTypeId = this.recordTypeId;
      if (this.id && 'Email' in data) clearBounceOnNewEmail(this.object, this.description, data);
      if (isLineItem(this.object)) lineItemPrices(data, this.fields.filter(f => this.writable(f)), this.values, changed);
      // A Lead save runs the active assignment rule when the offered box is checked, or when the layout hides
      // the box but defaults it on; api() sends FALSE otherwise.
      const box = this.assignBox, run = box ? (box.show ? this.assign : box.default) : false;
      const headers = this.object === 'Lead' ? { 'Sforce-Auto-Assign': run ? 'TRUE' : 'FALSE' } : undefined;
      const duplicateHeader = { 'Sforce-Duplicate-Rule-Header': `allowSave=${allowDuplicates}; includeRecordDetails=true` };
      const result = this.object === 'Quote' && !this.id ? await createQuote(data, duplicateHeader)
        : await api<{ id: string } | undefined>(`sobjects/${encodeURIComponent(this.object)}${this.id ? '/' + this.id : ''}`, this.id ? 'PATCH' : 'POST', data, undefined,
          { ...headers, ...duplicateHeader });
      if (version !== this.version) return null;
      this.original = Object.fromEntries(Object.entries(this.values).map(([name, value]) => [name, Array.isArray(value) ? [...value] : value]));
      const id = this.id || result?.id || null;
      if (id) await announceAction('a11y.saved');
      return id;
    } catch (e) {
      if (version !== this.version) return null;
      if (e instanceof ApiError && e.duplicates) {
        this.duplicates = e.duplicates; // the form asks; nothing was saved
        return null;
      }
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
