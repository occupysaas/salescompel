import type { Field } from '../api.ts';
// Isolate machine-readable values; names and prose follow their own script.
export function valueDirection(field: Pick<Field, 'type'>): 'ltr' | undefined {
  return ['id', 'email', 'url', 'phone', 'int', 'long', 'double', 'currency', 'percent', 'date', 'datetime', 'time'].includes(field.type) ? 'ltr' : undefined;
}
