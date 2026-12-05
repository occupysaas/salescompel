export interface Stage { ApiName: string; MasterLabel: string; SortOrder: number | null; IsActive?: boolean; IsClosed: boolean; IsWon: boolean }
export type Step = { apiName: string; label: string; state: 'complete' | 'current' | 'open' | 'closed'; collapsedClosed?: boolean };
export function pathSteps(stages: Stage[], current: string, labels: { value: string; label: string }[] = []): Step[] {
  const sorted = stages.filter(s => s.IsActive !== false).sort((a, b) => (a.SortOrder ?? Infinity) - (b.SortOrder ?? Infinity));
  const active = sorted.find(s => s.ApiName === current);
  const steps: Step[] = sorted.filter(s => !s.IsClosed).map(s => ({ apiName: s.ApiName, label: labels.find(p => p.value === s.ApiName)?.label ?? s.MasterLabel,
    state: s.ApiName === current ? 'current' : active && (active.IsClosed || (s.SortOrder ?? Infinity) < (active.SortOrder ?? Infinity)) ? 'complete' : 'open' }));
  const closed = sorted.filter(s => s.IsClosed);
  if (closed.length) steps.push({ apiName: active?.IsClosed ? active.ApiName : closed[0]!.ApiName, label: active?.IsClosed ? labels.find(p => p.value === active.ApiName)?.label ?? active.MasterLabel : '', state: 'closed', collapsedClosed: !active?.IsClosed });
  return steps;
}
export function nextStage(stages: Stage[], current: string): string | null {
  const steps = pathSteps(stages, current);
  const i = steps.findIndex(s => s.state === 'current');
  if (i < 0 && !stages.some(s => s.IsActive !== false && s.ApiName === current)) return steps.find(s => s.state === 'open')?.apiName ?? null;
  return i >= 0 && steps[i + 1]?.state === 'open' ? steps[i + 1]!.apiName : null;
}
export function pathActions(steps: Step[], selected: string, canEdit: boolean): { key: string; target: string | null }[] {
  if (!canEdit) return [];
  const index = steps.findIndex(s => s.apiName === selected), step = steps[index];
  if (!step) {
    const next = steps.find(s => s.state === 'open');
    return next ? [{ key: 'path.markComplete', target: next.apiName }] : [];
  }
  if (step.state === 'closed') return [{ key: 'path.closeTitle', target: null }];
  if (step.state !== 'current') return [{ key: 'path.markCurrent', target: step.apiName }];
  return steps[index + 1]?.state === 'open' ? [{ key: 'path.markComplete', target: steps[index + 1]!.apiName }] : [];
}
export function nextFocus(index: number, key: string, count: number, rtl: boolean): number {
  const delta = key === 'ArrowRight' ? (rtl ? -1 : 1) : key === 'ArrowLeft' ? (rtl ? 1 : -1) : key === 'ArrowDown' ? 1 : key === 'ArrowUp' ? -1 : 0;
  return count ? (index + delta + count) % count : index;
}
export function closeChoices(stages: Stage[], labels: { value: string; label: string }[] = []): Stage[] {
  return stages.filter(s => s.IsActive !== false && s.IsClosed).sort((a, b) => (a.SortOrder ?? Infinity) - (b.SortOrder ?? Infinity)).map(s => ({ ...s, MasterLabel: labels.find(p => p.value === s.ApiName)?.label ?? s.MasterLabel }));
}
export function pathError(code: string): string { return code === 'INSUFFICIENT_ACCESS_OR_READONLY' ? 'record.editDenied' : code; }

export function stageErrorLocation(error: string, dialogOpen: boolean): 'dialog' | 'record' | null {
  return error ? dialogOpen ? 'dialog' : 'record' : null;
}
export function stepButtonState(step: Step, selected: string, canEdit: boolean): { 'aria-disabled': true | undefined; 'aria-pressed': boolean | undefined } {
  return { 'aria-disabled': canEdit ? undefined : true, 'aria-pressed': canEdit ? step.apiName === selected : undefined };
}
export function dialogTabStops<T extends { type: string; name: string; checked?: boolean; disabled: boolean }>(controls: T[]): T[] {
  const enabled = controls.filter(control => !control.disabled);
  return enabled.filter(control => {
    if (control.type !== 'radio') return true;
    const group = enabled.filter(candidate => candidate.type === 'radio' && candidate.name === control.name);
    return control === (group.find(candidate => candidate.checked) ?? group[0]);
  });
}

export interface LeadStatus { ApiName: string; MasterLabel: string; SortOrder: number | null; IsDefault?: boolean; IsConverted: boolean; IsActive?: boolean }
export function leadPathSteps(statuses: LeadStatus[], current: string, labels: { value: string; label: string }[] = []): Step[] {
  return pathSteps(statuses.filter(s => !s.IsConverted).map(s => ({ ...s, IsClosed: false, IsWon: false })), current, labels);
}
