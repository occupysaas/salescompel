// Localized descriptions of workflow support, actions, and schedules.
import { t, language, languages, i18n } from '../i18n';
import { ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import type { WorkflowAction, RuleDetail, RuleSummary } from './workflow-rules-api.ts';
export const workflowLabel = (key: string, values?: Record<string, string | number>) => t('setup.workflow.' + key, values);
export function workflowFailure(error: unknown) {
  return error instanceof ApiError && error.status === 403 ? workflowLabel('noAccess') : failure(error, t);
}
export function label(group: string, value = '', fallback = value) {
  const key = 'setup.workflow.' + group + '.' + value;
  return i18n.global.te(key) ? t(key) : fallback;
}
export const locale = () => languages.find(l => l.code === language.value)?.bcp47;
function quantity(key: string, count: number, values: Record<string, string> = {}) {
  const form = new Intl.PluralRules(locale()).select(count);
  return workflowLabel(key + '.' + (form === 'one' || form === 'two' ? form : 'other'), { count, ...values });
}
export function scheduled(offset: number, unit: string, field: string) {
  const interval = quantity(unit.toLowerCase() === 'hours' ? 'hours' : 'days', Math.abs(offset));
  const source = field.split('.').pop()?.replace(/__c$/, '').replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2');
  return workflowLabel(offset < 0 ? 'before' : 'after', { interval, source: source || workflowLabel('ruleRuns') });
}
export function actionText(a: WorkflowAction) {
  if (a.type === 'Task') return workflowLabel('taskDetail', { subject: a.subject || a.name,
    assignee: a.assignedTo || label('assignee', a.assignedToType?.toLowerCase(), a.assignedToType),
    due: scheduled(a.dueDateOffset ?? 0, 'days', a.offsetFromField || '') });
  if (a.type === 'FieldUpdate') {
    let value = label('operation', a.operation);
    switch (a.operation) {
      case 'Literal': value = a.value || label('operation', 'Null'); break;
      case 'Formula': value += ' — ' + (a.formula ?? ''); break;
      case 'LookupValue': value = a.lookupValue ?? ''; break;
    }
    return workflowLabel('update', { field: [a.targetObject, a.field].filter(Boolean).join('.'), value });
  }
  return label('kind', a.type);
}
export function groups(rule: RuleDetail) {
  return [{ id: '', title: workflowLabel('immediate'), actions: rule.actions }, ...rule.timeTriggers.map(timer => ({
    id: timer.id, title: scheduled(timer.offset, timer.unit, timer.field), actions: timer.actions }))];
}
// These checker messages repeat the code without identifying a field or action.
const genericMessages = new Set(['Email alert is not sent', 'Outbound message is not sent',
  'Assignee notification is not sent', 'No runnable workflow action',
  'Invalid target field for field update.', 'An invalid option has been chosen.']);
export function reasonText(code = '', message = '') {
  const title = label('reason', code);
  if (!title) return message;
  if (!message || message === title || genericMessages.has(message)) return title;
  const detail = message.replace(/^(?:Unsupported workflow action|Unsupported task assignee): /, '').trim();
  return detail ? title + ' — ' + detail : title;
}
export function runs(summary: RuleSummary) {
  if (!summary.runs) {
    const reason = summary.firstReason;
    const text = reasonText(reason?.code || 'no-runnable-action', reason?.message);
    return workflowLabel('cannot', { reason: reason?.action ? reason.action + ' — ' + text : text });
  }
  if (!summary.missing) return t('setup.assignmentRules.canRun');
  const kinds = summary.missingTypes.map(type => label('kind', type));
  return quantity('partial', summary.missing, { kinds: new Intl.ListFormat(locale()).format(kinds) });
}
