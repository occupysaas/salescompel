// State for the formula fields list and editor. Components stay thin; this holds the logic.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { ApiError } from '../api.ts';
import { describe as liveDescribe } from '../records/metadata.ts';
import { CHECK_DELAY, failure, formatProblem, type CheckStatus } from './rule-state.ts';
import type { Problem } from './rules-api.ts';
import { fieldsApi, type FieldsApi, type FormulaField, type FormulaFieldProps, type FormulaReturnType } from './fields-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;
type Describe = (object: string) => Promise<{ fields: unknown[]; label?: string }>;
interface Timers { set(run: () => void, ms: number): unknown; clear(handle: unknown): void }
const realTimers: Timers = { set: (run, ms) => setTimeout(run, ms), clear: handle => clearTimeout(handle as ReturnType<typeof setTimeout>) };

export const NUMERIC_TYPES: readonly FormulaReturnType[] = ['Number', 'Currency', 'Percent'];
export const isNumeric = (type: FormulaReturnType): boolean => NUMERIC_TYPES.includes(type);
/** A custom field API name: a letter, then letters, digits and single underscores, ending in __c. */
export const validFieldName = (name: string): boolean => /^[A-Za-z](?:_?[A-Za-z0-9])*__c$/.test(name);
/** The list's status cell: "Calculated", or why the field is not. */
export const fieldStatus = (field: Pick<FormulaField, 'calculated' | 'reason'>, t: Translate): string =>
  field.calculated ? t('setup.calculated') : t('setup.notCalculated', { reason: field.reason });

export class FieldListState {
  object = ''; fields: FormulaField[] = []; label = '';
  loading = false; error = ''; deleting = false; deleteError = '';
  private version = 0;
  private api: FieldsApi; private describe: Describe; private t: Translate;
  constructor(t: Translate, api: FieldsApi = fieldsApi(), describe: Describe = liveDescribe) { this.t = t; this.api = api; this.describe = describe; }
  cancel(): void { this.version++; }
  /** refresh keeps the rows on screen while loading (after a modal closes); a failure still clears them. */
  async load(object = this.object, refresh = false): Promise<void> {
    const version = ++this.version;
    this.object = object; this.error = ''; this.loading = true;
    if (!refresh) this.fields = [];
    try {
      const [fields, description] = await Promise.all([this.api.list(object), this.describe(object).catch(() => ({ fields: [] as unknown[], label: undefined }))]);
      if (version !== this.version) return;
      this.fields = [...fields].sort((a, b) => a.label.localeCompare(b.label));
      this.label = description.label ?? object;
    } catch (e) {
      if (version === this.version) { this.fields = []; this.error = failure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  status(field: FormulaField): string { return fieldStatus(field, this.t); }
  async remove(fullName: string): Promise<boolean> {
    this.deleting = true; this.deleteError = '';
    try {
      await this.api.remove(fullName);
      this.fields = this.fields.filter(f => f.fullName !== fullName);
      return true;
    } catch (e) { this.deleteError = failure(e, this.t); return false; }
    finally { this.deleting = false; }
  }
}

const blank = (object: string): FormulaFieldProps => ({ object, name: '', label: '', formula: '', returnType: 'Number', precision: 18, scale: 2, blankAsZero: true });

export class FieldEditorState {
  object = ''; fullName = '';
  form: FormulaFieldProps = blank('');
  loading = false; loadError = '';
  saving = false; saveError = ''; saveProblems: Problem[] = [];
  checkStatus: CheckStatus = 'idle'; checkProblems: Problem[] = [];
  private original = '';
  private checkVersion = 0; private loadVersion = 0;
  private timer: unknown;
  private api: FieldsApi; private timers: Timers; private t: Translate;
  constructor(t: Translate, api: FieldsApi = fieldsApi(), timers: Timers = realTimers) { this.t = t; this.api = api; this.timers = timers; }
  private snapshot(): string { return JSON.stringify(this.payload()); }
  get dirty(): boolean { return !this.loading && !this.loadError && this.snapshot() !== this.original; }
  get numeric(): boolean { return isNumeric(this.form.returnType); }
  get canSave(): boolean {
    return !this.loading && !this.saving && !this.loadError && validFieldName(this.form.name.trim()) && !!this.form.label.trim() && !!this.form.formula.trim()
      && (!this.numeric || (Number.isInteger(this.form.scale) && this.form.scale >= 0 && this.form.scale <= this.form.precision));
  }
  /** What is sent: sizes only for a number, and the name as typed. */
  payload(): FormulaFieldProps {
    const numeric = this.numeric;
    return { ...this.form, object: this.object, name: this.form.name.trim(), label: this.form.label.trim(), precision: numeric ? this.form.precision : 0, scale: numeric ? this.form.scale : 0 };
  }
  cancel(): void { this.loadVersion++; this.checkVersion++; this.timers.clear(this.timer); }

  async load(object: string, fullName = ''): Promise<void> {
    const version = ++this.loadVersion;
    this.cancel(); this.loadVersion = version;
    Object.assign(this, { object, fullName, form: blank(object), loadError: '', saveError: '', saveProblems: [], checkStatus: 'idle', checkProblems: [], loading: true });
    try {
      const field = fullName ? await this.api.get(fullName) : null;
      if (version !== this.loadVersion) return;
      if (field) {
        const numeric = isNumeric(field.returnType);
        this.form = { object, name: field.name, label: field.label, formula: field.formula ?? '', returnType: field.returnType, precision: numeric ? field.precision : 18, scale: numeric ? field.scale : 2, blankAsZero: field.blankAsZero };
      }
      this.original = this.snapshot();
      if (field) void this.runCheck();
    } catch (e) {
      if (version === this.loadVersion) this.loadError = failure(e, this.t);
    } finally { if (version === this.loadVersion) this.loading = false; }
  }

  /** Call on every edit of the formula, return type or blank handling: checks CHECK_DELAY ms after the last one. */
  definitionChanged(): void {
    this.timers.clear(this.timer);
    this.checkVersion++;
    // The old answer was about another definition: never leave it showing.
    this.checkProblems = [];
    if (!this.form.formula.trim()) { this.checkStatus = 'idle'; return; }
    this.checkStatus = 'checking';
    this.timer = this.timers.set(() => { void this.runCheck(); }, CHECK_DELAY);
  }
  async runCheck(): Promise<void> {
    const version = ++this.checkVersion;
    if (!this.form.formula.trim()) { this.checkStatus = 'idle'; return; }
    this.checkStatus = 'checking';
    try {
      const result = await this.api.check(this.payload());
      if (version !== this.checkVersion) return;
      this.checkProblems = result.problems ?? [];
      this.checkStatus = result.ok ? 'ok' : 'problems';
    } catch { if (version === this.checkVersion) { this.checkProblems = []; this.checkStatus = 'error'; } }
  }
  /** The syntax line: "Syntax OK", each problem at its line and column, or nothing. */
  checkMessages(): string[] {
    if (this.checkStatus === 'ok') return [this.t('setup.syntaxOk')];
    if (this.checkStatus === 'checking') return [this.t('setup.checking')];
    if (this.checkStatus === 'error') return [this.t('setup.checkFailed')];
    if (this.checkStatus === 'problems') return this.checkProblems.map(p => formatProblem(p, this.t));
    return [];
  }

  /** Saves; returns the saved field, or null with the error shown inline. */
  async save(): Promise<FormulaField | null> {
    if (!this.canSave) return null;
    this.saving = true; this.saveError = ''; this.saveProblems = [];
    try {
      const body = this.payload();
      const saved = this.fullName ? await this.api.update(this.fullName, body) : await this.api.create(body);
      this.original = this.snapshot();
      return saved;
    } catch (e) {
      this.saveError = failure(e, this.t);
      this.saveProblems = e instanceof ApiError ? e.problems ?? [] : [];
      return null;
    } finally { this.saving = false; }
  }
  saveProblemMessages(): string[] { return this.saveProblems.map(p => formatProblem(p, this.t)); }
}
