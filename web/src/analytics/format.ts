import { formatValue, type FieldInfo } from '../records/fields.ts';
import { t } from '../i18n';
import type { Cell } from './api.ts';

// Intl accepts decimal text exactly; no display arithmetic passes through Number.
export function formatMeasure(value: string | null, type: string, locale: string, currency = 'USD'): string {
  const scale = type === 'currency' ? 2 : (value?.split('.')[1]?.length ?? 0);
  // Integer fields can produce fractional averages. Preserve that decimal scale.
  const displayType = type === 'int' && scale > 0 ? 'double' : type;
  const field: FieldInfo = { name: '', type: displayType, scale, length: 0, nillable: true, createable: false, updateable: false };
  return formatValue(field, value, locale, currency);
}
export function groupLabel(label: string): string {
  return label === '(blank)' ? t('analytics.blank') : label;
}
export function formatCell(value: Cell | undefined, type: string, locale: string, currency: string): string {
  if (value == null) return '—';
  if (typeof value === 'object' && 'name' in value) return value.name ?? '—';
  if (type === 'boolean') return formatValue({ name: '', type, length: 0, nillable: true, createable: false, updateable: false }, value, locale, currency);
  return formatMeasure(String(value), type, locale, currency);
}
