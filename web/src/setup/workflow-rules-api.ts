// Setup workflow rule HTTP representations and requests.
import { api } from '../api.ts';
import type { AssignmentCriterion } from './assignment-rules-api.ts';

export interface WorkflowReason { action: string; code: string; message: string }
export interface WorkflowReport { runs: boolean; missing: WorkflowReason[]; reasons: WorkflowReason[] }
export interface RuleSummary {
  id: string; name: string; object: string; active: boolean; declaredActive: boolean;
  trigger: string; runs: boolean; missing: number; missingTypes: string[]; firstReason?: WorkflowReason;
}
export interface WorkflowAction {
  type: string; name: string; runs: boolean; notificationNotSent?: boolean; code?: string; message?: string;
  field?: string; operation?: string; lookupValue?: string; value?: string; formula?: string; targetObject?: string;
  subject?: string; assignedToType?: string; assignedTo?: string; offsetFromField?: string; dueDateOffset?: number;
}
export interface WorkflowItem { id: string; recordId: string; state: string; dueAt: string; attempts: number; error: string }
export interface RuleDetail extends RuleSummary {
  formula: string; booleanFilter: string; criteria: AssignmentCriterion[]; report: WorkflowReport;
  actions: WorkflowAction[]; timeTriggers: { id: string; offset: number; unit: string; field: string; actions: WorkflowAction[] }[];
  items: WorkflowItem[];
}
const base = 'candidate/workflowRules';
const path = (id: string) => base + '/' + encodeURIComponent(id);
export const workflowApi = {
  list: (object = '') => api<RuleSummary[]>(base + (object ? '?object=' + encodeURIComponent(object) : '')),
  get: (id: string) => api<RuleDetail>(path(id)),
  toggle: (id: string, active: boolean) => api<RuleDetail>(path(id) + (active ? '/deactivate' : '/activate'), 'POST'),
  remove: (id: string, item: string) => api<void>(path(id) + '/items/' + encodeURIComponent(item), 'DELETE'),
};
