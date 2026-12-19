import { t, language, languages, i18n } from '../i18n';
import { ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import { workflowApi, type WorkflowAction, type RuleDetail, type RuleSummary } from './workflow-rules-api.ts';
export const w = (key: string, values?: Record<string, string | number>) => t('setup.workflow.' + key, values);
export function workflowFailure(error: unknown) {
  return error instanceof ApiError && error.status === 403 ? w('noAccess') : failure(error, t);
}
export function label(group: string, value = '') {
  const key = 'setup.workflow.' + group + '.' + value;
  return i18n.global.te(key) ? t(key) : value;
}
export const locale = () => languages.find(l => l.code === language.value)?.bcp47;
function quantity(key: string, count: number, values: Record<string, string> = {}) {
  const form = new Intl.PluralRules(locale()).select(count);
  return w(key + '.' + (form === 'one' || form === 'two' ? form : 'other'), { count, ...values });
}
export function scheduled(offset: number, unit: string, field: string) {
  const interval = quantity(unit.toLowerCase() === 'hours' ? 'hours' : 'days', Math.abs(offset));
  const source = field.split('.').pop()?.replace(/__c$/, '').replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2');
  return w(offset < 0 ? 'before' : 'after', { interval, source: source || w('ruleRuns') });
}
export function actionText(a: WorkflowAction) {
  if (a.type === 'Task') return w('taskDetail', { subject: a.subject || a.name,
    assignee: a.assignedTo || label('assignee', a.assignedToType?.toLowerCase()),
    due: scheduled(a.dueDateOffset ?? 0, 'days', a.offsetFromField || '') });
  if (a.type === 'FieldUpdate') return w('update', { field: [a.targetObject, a.field].filter(Boolean).join('.'),
    value: a.formula || a.lookupValue || a.value || label('operation', a.operation) });
  return label('kind', a.type);
}
export function groups(rule: RuleDetail) {
  return [{ id: '', title: w('immediate'), actions: rule.actions }, ...rule.timeTriggers.map(timer => ({
    id: timer.id, title: scheduled(timer.offset, timer.unit, timer.field), actions: timer.actions }))];
}
export async function loadRow(summary: RuleSummary) {
  const detail = !summary.runs || summary.missing ? await workflowApi.get(summary.id) : null;
  return { summary: detail ?? summary, detail };
}
export function runs({ summary, detail }: Awaited<ReturnType<typeof loadRow>>) {
  if (!summary.runs) return w('cannot', { reason: detail?.report.reasons[0]?.message || w('reason.no-runnable-action') });
  if (!summary.missing || !detail) return t('setup.assignmentRules.canRun');
  const kinds = new Set(groups(detail).flatMap(g => g.actions.filter(a => !a.runs).map(a => label('kind', a.type))));
  return quantity('partial', summary.missing, { kinds: new Intl.ListFormat(locale()).format([...kinds]) });
}
