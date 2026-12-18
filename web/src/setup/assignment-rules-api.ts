// Client for the Setup page's Lead assignment rule endpoints (candidate/assignmentRules). All of them need
// Modify All Data; the Lead form's checkbox read (candidate/assignmentRules/checkbox) lives in form-state.ts.
import { api, type AssignmentReason } from '../api.ts';

export type Request = (path: string, method?: string, data?: unknown) => Promise<unknown>;
export type { AssignmentReason };
/** What the support check found: runs is true when no reason stops the rule; warnings never do. */
export interface AssignmentReport { runs: boolean; reasons: AssignmentReason[]; warnings: AssignmentReason[] }
/** One rule in the list. active is the real state; declaredActive is what the deployed file says. */
export interface AssignmentRule {
  id: string;
  object: string;
  name: string;
  active: boolean;
  declaredActive: boolean;
  /** How many entries the rule has. */
  entries: number;
}
/** One criterion of an entry; valueField is set instead of value when the file compares with another field. */
export interface AssignmentCriterion { field: string; operation: string; value: string; valueField: string }
/** One entry, in rule order (order starts at 1). assignedToName is empty when the assignee isn't a known user. */
export interface AssignmentEntry {
  order: number;
  assignedTo: string;
  assignedToName: string;
  assignedToType: string;
  criteria: AssignmentCriterion[];
  booleanFilter: string;
  formula: string;
  template: string;
}
/** A rule with its entries and the support check computed when it was read. */
export interface AssignmentRuleDetail {
  id: string;
  object: string;
  name: string;
  active: boolean;
  declaredActive: boolean;
  entries: AssignmentEntry[];
  report: AssignmentReport;
}

const base = 'candidate/assignmentRules';
const enc = encodeURIComponent;
export const assignmentRulesApi = (request: Request = api) => ({
  list: () => request(base) as Promise<AssignmentRule[]>,
  get: (id: string) => request(`${base}/${enc(id)}`) as Promise<AssignmentRuleDetail>,
  activate: (id: string) => request(`${base}/${enc(id)}/activate`, 'POST') as Promise<AssignmentRuleDetail>,
  deactivate: (id: string) => request(`${base}/${enc(id)}/deactivate`, 'POST') as Promise<AssignmentRuleDetail>,
});
export type AssignmentRulesApi = ReturnType<typeof assignmentRulesApi>;

export const listAssignmentRules = (): Promise<AssignmentRule[]> => assignmentRulesApi().list();
export const getAssignmentRule = (id: string): Promise<AssignmentRuleDetail> => assignmentRulesApi().get(id);
export const activateAssignmentRule = (id: string): Promise<AssignmentRuleDetail> => assignmentRulesApi().activate(id);
export const deactivateAssignmentRule = (id: string): Promise<AssignmentRuleDetail> => assignmentRulesApi().deactivate(id);
