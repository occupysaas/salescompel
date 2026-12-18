// State for Setup → Assignment rules: the Lead rule list and one rule's detail. Components stay thin; this
// holds the logic. Every message here is plain text: the components render it with {{ }}, never as HTML.
import { ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import {
  assignmentRulesApi, type AssignmentCriterion, type AssignmentEntry, type AssignmentReason, type AssignmentReport,
  type AssignmentRule, type AssignmentRuleDetail, type AssignmentRulesApi,
} from './assignment-rules-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;

/** The message a failed request shows; a 403 names the permission assignment rules need. */
export function assignmentFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.status === 403) return t('setup.assignmentRules.noAccess');
  return failure(e, t);
}

/** One criterion as a line of text: "field operation value", the compared field when there is no value. */
export function criterionLine(c: AssignmentCriterion): string {
  return [c.field, c.operation, c.value || c.valueField].filter(part => part !== '').join(' ');
}

/** The reasons and warnings of one entry; entry 0 holds those of the rule as a whole. */
export function entryFindings(report: AssignmentReport | null | undefined, entry: number): { reasons: AssignmentReason[]; warnings: AssignmentReason[] } {
  return {
    reasons: (report?.reasons ?? []).filter(r => r.entry === entry),
    warnings: (report?.warnings ?? []).filter(r => r.entry === entry),
  };
}

export class AssignmentRuleListState {
  rules: AssignmentRule[] = []; loading = false; error = '';
  private version = 0;
  private api: AssignmentRulesApi; private t: Translate;
  constructor(t: Translate, api: AssignmentRulesApi = assignmentRulesApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  /** refresh keeps the rows on screen while loading (after a modal closes); a failure still clears them. */
  async load(refresh = false): Promise<void> {
    const version = ++this.version;
    this.error = ''; this.loading = true;
    if (!refresh) this.rules = [];
    try {
      const rules = await this.api.list();
      if (version === this.version) this.rules = rules;
    } catch (e) {
      if (version === this.version) { this.rules = []; this.error = assignmentFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
}

export class AssignmentRuleDetailState {
  id = ''; rule: AssignmentRuleDetail | null = null;
  loading = false; loadError = '';
  busy = false; actionError = '';
  /** The report of a refused activation (409); the rule stays as it was. */
  refusal: AssignmentReport | null = null;
  private version = 0;
  private api: AssignmentRulesApi; private t: Translate;
  constructor(t: Translate, api: AssignmentRulesApi = assignmentRulesApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  /** The entries in rule order. */
  get entries(): AssignmentEntry[] { return [...this.rule?.entries ?? []].sort((a, b) => a.order - b.order); }

  async load(id = this.id): Promise<void> {
    const version = ++this.version;
    Object.assign(this, { id, rule: null, loadError: '', actionError: '', refusal: null, loading: true });
    try {
      const rule = await this.api.get(id);
      if (version === this.version) this.rule = rule;
    } catch (e) {
      if (version === this.version) this.loadError = assignmentFailure(e, this.t);
    } finally { if (version === this.version) this.loading = false; }
  }
  /** Activates the rule; true when it now runs. A refusal keeps the rule as it was and shows the report. */
  activate(): Promise<boolean> { return this.run(() => this.api.activate(this.id)); }
  deactivate(): Promise<boolean> { return this.run(() => this.api.deactivate(this.id)); }

  private async run(call: () => Promise<AssignmentRuleDetail>): Promise<boolean> {
    if (this.busy || !this.rule) return false;
    const version = this.version;
    this.busy = true; this.actionError = ''; this.refusal = null;
    try {
      const rule = await call();
      if (version === this.version) this.rule = rule;
      return true;
    } catch (e) {
      if (version !== this.version) return false;
      if (e instanceof ApiError && e.status === 409 && e.assignmentReport) this.refusal = e.assignmentReport;
      else this.actionError = assignmentFailure(e, this.t);
      return false;
    } finally { this.busy = false; }
  }
}
