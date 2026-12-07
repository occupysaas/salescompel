export const TABBABLE = 'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])';

// Radio groups count as one stop: the checked radio, else the first enabled one.
export function tabStops<T extends { type: string; name: string; checked?: boolean; disabled: boolean }>(controls: T[]): T[] {
  const enabled = controls.filter(control => !control.disabled);
  return enabled.filter(control => {
    if (control.type !== 'radio') return true;
    const group = enabled.filter(candidate => candidate.type === 'radio' && candidate.name === control.name);
    return control === (group.find(candidate => candidate.checked) ?? group[0]);
  });
}

// The element to focus when Tab (or Shift+Tab) would leave the first or last stop, else null.
export function wrapFocus(stops: HTMLElement[], active: Element | null, shift: boolean): HTMLElement | null {
  const first = stops[0], last = stops.at(-1);
  if (shift && active === first) return last ?? null;
  if (!shift && active === last) return first ?? null;
  return null;
}
