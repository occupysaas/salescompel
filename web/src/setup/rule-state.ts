// State for the validation rules list and editor. Components stay thin; this holds the logic.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { ApiError, type Field } from '../api.ts';
import { describe as liveDescribe } from '../records/metadata.ts';
import { errorCode, limitCode } from '../records/errors.ts';
import { errorKey, isErrorCode, knownError } from '../error-messages.ts';
import { rulesApi, type Problem, type Rule, type RuleFields, type RulesApi, type TestResult } from './rules-api.ts';

export const CHECK_DELAY = 400;
type Translate = (key: string, values?: Record<string, string | number>) => string;
type Describe = (object: string) => Promise<{ fields: Field[] }>;
interface Timers { set(run: () => void, ms: number): unknown; clear(handle: unknown): void }
const realTimers: Timers = { set: (run, ms) => setTimeout(run, ms), clear: handle => clearTimeout(handle as ReturnType<typeof setTimeout>) };

/** "Line 2, column 5: Unknown field Foo" */
export const formatProblem = (p: Problem, t: Translate): string => t('setup.problemAt', { line: p.line, col: p.col, message: p.message });

/** Whether the formula calls ISCHANGED or PRIORVALUE (outside strings and comments): those can't be tested against stored records. */
export function usesPriorValue(formula: string): boolean {
  // One pass, so a comment marker inside a string (or a quote inside a comment) is read correctly.
  const code = formula.replace(/"(?:[^"\\]|\\.)*"?|'(?:[^'\\]|\\.)*'?|\/\*[\s\S]*?(?:\*\/|$)/g, ' ');
  return /\b(?:ISCHANGED|PRIORVALUE)\s*\(/i.test(code);
}

/** The fields an error can show at: ones a person can edit, by label. */
export function displayFields(fields: Field[], current = ''): { name: string; label: string }[] {
  const list = fields.filter(f => f.createable || f.updateable || f.name === current)
    .map(f => ({ name: f.name, label: f.label ?? f.name }));
  if (current && !list.some(f => f.name === current)) list.push({ name: current, label: current });
  return list.sort((a, b) => a.label.localeCompare(b.label));
}

/** The list's "Error location" cell: the field's label, or "Top of page". */
export function errorLocation(rule: Pick<Rule, 'errorDisplayField'>, fields: Field[], t: Translate): string {
  if (!rule.errorDisplayField) return t('setup.topOfPage');
  return fields.find(f => f.name === rule.errorDisplayField)?.label ?? rule.errorDisplayField;
}

/** The message a failed request shows: the server's own text for rule errors, else a code. */
export function failure(e: unknown, t: Translate): string {
  // A refusal for volume stays a limit code, which RequestError and the modal put in words (Plan 48).
  const limit = limitCode(e);
  if (limit) return limit;
  if (e instanceof ApiError && e.status === 403) return t('setup.noAccess');
  if (e instanceof ApiError && e.message && e.message !== e.code) return e.message;
  const code = errorCode(e);
  if (!isErrorCode(code)) return code;
  return knownError(code) ? t(errorKey(code)) : `${t(errorKey(code))} ${code}`;
}

export class RuleListState {
  object = ''; rules: Rule[] = []; fields: Field[] = []; label = '';
  loading = false; error = ''; deleting = false; deleteError = '';
  private version = 0;
  private api: RulesApi; private describe: Describe; private t: Translate;
  constructor(t: Translate, api: RulesApi = rulesApi(), describe: Describe = liveDescribe) { this.t = t; this.api = api; this.describe = describe; }
  cancel(): void { this.version++; }
  /** refresh keeps the rows on screen while loading (after a modal closes); a failure still clears them. */
  async load(object = this.object, refresh = false): Promise<void> {
    const version = ++this.version;
    this.object = object; this.error = ''; this.loading = true;
    if (!refresh) this.rules = [];
    try {
      const [rules, description] = await Promise.all([this.api.list(object), this.describe(object).catch(() => ({ fields: [] as Field[] }))]);
      if (version !== this.version) return;
      this.rules = [...rules].sort((a, b) => a.name.localeCompare(b.name));
      this.fields = description.fields;
      this.label = (description as { label?: string }).label ?? object;
    } catch (e) {
      if (version === this.version) { this.rules = []; this.error = failure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  location(rule: Rule): string { return errorLocation(rule, this.fields, this.t); }
  async remove(fullName: string): Promise<boolean> {
    this.deleting = true; this.deleteError = '';
    try {
      await this.api.remove(fullName);
      this.rules = this.rules.filter(r => r.fullName !== fullName);
      return true;
    } catch (e) { this.deleteError = failure(e, this.t); return false; }
    finally { this.deleting = false; }
  }
}

export type CheckStatus = 'idle' | 'checking' | 'ok' | 'problems' | 'error';
export type Location = 'top' | 'field';
const blank = (object: string): RuleFields => ({ object, name: '', active: true, description: '', formula: '', errorMessage: '', errorDisplayField: '' });

export class RuleEditorState {
  object = ''; fullName = '';
  form: RuleFields = blank('');
  location: Location = 'top';
  fields: Field[] = [];
  loading = false; loadError = '';
  saving = false; saveError = ''; saveProblems: Problem[] = [];
  checkStatus: CheckStatus = 'idle'; checkProblems: Problem[] = [];
  testing = false; testResult: TestResult | null = null; testError = ''; testProblems: Problem[] = [];
  private original = '';
  private checkVersion = 0; private testVersion = 0; private loadVersion = 0;
  private timer: unknown;
  private api: RulesApi; private describe: Describe; private timers: Timers; private t: Translate;
  constructor(t: Translate, api: RulesApi = rulesApi(), describe: Describe = liveDescribe, timers: Timers = realTimers) {
    this.t = t; this.api = api; this.describe = describe; this.timers = timers;
  }
  private snapshot(): string { return JSON.stringify(this.payload()); }
  get dirty(): boolean { return !this.loading && !this.loadError && this.snapshot() !== this.original; }
  get testBlocked(): boolean { return usesPriorValue(this.form.formula); }
  get choices() { return displayFields(this.fields, this.form.errorDisplayField); }
  get canSave(): boolean {
    return !this.loading && !this.saving && !this.loadError && !!this.form.name.trim() && !!this.form.formula.trim() && !!this.form.errorMessage.trim()
      && (this.location === 'top' || !!this.form.errorDisplayField);
  }
  payload(): RuleFields { return { ...this.form, object: this.object, errorDisplayField: this.location === 'field' ? this.form.errorDisplayField : '' }; }
  cancel(): void { this.loadVersion++; this.checkVersion++; this.testVersion++; this.timers.clear(this.timer); }

  async load(object: string, fullName = ''): Promise<void> {
    const version = ++this.loadVersion;
    this.cancel(); this.loadVersion = version;
    Object.assign(this, { object, fullName, form: blank(object), location: 'top', fields: [], loadError: '', saveError: '', saveProblems: [], checkStatus: 'idle', checkProblems: [], testResult: null, testError: '', testProblems: [], loading: true });
    try {
      const [description, rule] = await Promise.all([this.describe(object), fullName ? this.api.get(fullName) : Promise.resolve(null)]);
      if (version !== this.loadVersion) return;
      this.fields = description.fields;
      if (rule) {
        this.form = { object, name: rule.name, active: rule.active, description: rule.description ?? '', formula: rule.formula ?? '', errorMessage: rule.errorMessage ?? '', errorDisplayField: rule.errorDisplayField ?? '' };
        this.location = rule.errorDisplayField ? 'field' : 'top';
      }
      this.original = this.snapshot();
      if (rule) this.runCheck();
    } catch (e) {
      if (version === this.loadVersion) this.loadError = failure(e, this.t);
    } finally { if (version === this.loadVersion) this.loading = false; }
  }

  /** Call on every formula edit: checks the syntax CHECK_DELAY ms after typing stops, and drops a stale test result. */
  formulaChanged(): void {
    this.timers.clear(this.timer);
    this.checkVersion++;
    this.testVersion++; this.testing = false; this.testResult = null; this.testError = ''; this.testProblems = [];
    // The old answer was about other text: never leave it showing.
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
      const result = await this.api.check(this.object, this.form.formula);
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

  async test(): Promise<void> {
    if (this.testBlocked || !this.form.formula.trim()) return;
    const version = ++this.testVersion;
    this.testing = true; this.testResult = null; this.testError = ''; this.testProblems = [];
    try {
      const result = await this.api.test(this.object, this.form.formula);
      if (version === this.testVersion) this.testResult = { ...result, records: (result.records ?? []).slice(0, 20) };
    } catch (e) {
      if (version !== this.testVersion) return;
      this.testError = e instanceof ApiError && e.status === 503 && e.code === 'REQUEST_RUNNING_TOO_LONG' ? this.t('setup.testTimeout') : failure(e, this.t);
      this.testProblems = e instanceof ApiError ? e.problems ?? [] : [];
    } finally { if (version === this.testVersion) this.testing = false; }
  }

  /** Saves; returns the saved rule, or null with the error shown inline. */
  async save(): Promise<Rule | null> {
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
  testProblemMessages(): string[] { return this.testProblems.map(p => formatProblem(p, this.t)); }
}
