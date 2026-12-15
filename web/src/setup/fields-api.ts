// Client for the formula field endpoints (candidate/formulaFields). All of them need Modify All Data.
import { api } from '../api.ts';
import type { CheckResult, Request } from './rules-api.ts';

export const RETURN_TYPES = ['Number', 'Currency', 'Percent', 'Text', 'Date', 'DateTime', 'Checkbox'] as const;
export type FormulaReturnType = typeof RETURN_TYPES[number];
/** The properties a person edits; fullName is <object>.<name>. */
export interface FormulaFieldProps {
  object: string;
  /** The API name, ending in __c. It can't change after the field is created. */
  name: string;
  label: string;
  formula: string;
  returnType: FormulaReturnType;
  precision: number;
  scale: number;
  blankAsZero: boolean;
}
export interface FormulaField extends FormulaFieldProps {
  fullName: string;
  /** False while the engine can't calculate the formula; reason says why. */
  calculated: boolean;
  reason: string;
}

const base = 'candidate/formulaFields';
const enc = encodeURIComponent;
export const fieldsApi = (request: Request = api) => ({
  list: (object: string) => request(`${base}?object=${enc(object)}`) as Promise<FormulaField[]>,
  get: (fullName: string) => request(`${base}/${enc(fullName)}`) as Promise<FormulaField>,
  create: (props: FormulaFieldProps) => request(base, 'POST', props) as Promise<FormulaField>,
  update: (fullName: string, props: FormulaFieldProps) => request(`${base}/${enc(fullName)}`, 'PATCH', props) as Promise<FormulaField>,
  remove: (fullName: string) => request(`${base}/${enc(fullName)}`, 'DELETE') as Promise<void>,
  check: (props: FormulaFieldProps) => request(`${base}/check`, 'POST', props) as Promise<CheckResult>,
});
export type FieldsApi = ReturnType<typeof fieldsApi>;
