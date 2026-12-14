// Client for the validation rule endpoints (candidate/validationRules). All of them need Modify All Data.
import { api } from '../api.ts';

export type Request = (path: string, method?: string, data?: unknown) => Promise<unknown>;
export interface Problem { message: string; line: number; col: number }
/** The fields a person edits; fullName is <object>.<name>. */
export interface RuleFields {
  object: string;
  name: string;
  active: boolean;
  description: string;
  formula: string;
  errorMessage: string;
  /** Empty for the top of the page. */
  errorDisplayField: string;
}
export interface Rule extends RuleFields {
  fullName: string;
  accepted: boolean;
  problem: string;
  modifiedBy: string;
  modifiedAt: string;
}
export interface CheckResult { ok: boolean; problems: Problem[] }
export interface TestResult { total: number; failing: number; records: { id: string; name: string }[] }

const base = 'candidate/validationRules';
const enc = encodeURIComponent;
export const rulesApi = (request: Request = api) => ({
  list: (object: string) => request(`${base}?object=${enc(object)}`) as Promise<Rule[]>,
  get: (fullName: string) => request(`${base}/${enc(fullName)}`) as Promise<Rule>,
  create: (fields: RuleFields) => request(base, 'POST', fields) as Promise<Rule>,
  update: (fullName: string, fields: RuleFields) => request(`${base}/${enc(fullName)}`, 'PATCH', fields) as Promise<Rule>,
  remove: (fullName: string) => request(`${base}/${enc(fullName)}`, 'DELETE') as Promise<void>,
  check: (object: string, formula: string) => request(`${base}/check`, 'POST', { object, formula }) as Promise<CheckResult>,
  test: (object: string, formula: string) => request(`${base}/test`, 'POST', { object, formula }) as Promise<TestResult>,
});
export type RulesApi = ReturnType<typeof rulesApi>;
