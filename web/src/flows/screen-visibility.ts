import { RawNumber } from '../records/fields.ts';
import type { Answers, Condition, FieldView, Scalar, ScreenView } from './screen-flows-api.ts';

// Significant digits and the decimal point's position, so neither large values
// nor rounding a halfway case depends on IEEE-754 (or expanding an exponent).
interface Decimal { sign: number; digits: string; point: bigint }
function decimal(raw: Scalar, scale?: number): Decimal | null {
  if (typeof raw !== 'number' && !(raw instanceof RawNumber)) return null;
  const m = /^(-?)(\d+)(?:\.(\d+))?(?:e([+-]?\d+))?$/i.exec(String(raw));
  if (!m) return null;
  const all = m[2] + (m[3] ?? '');
  let digits = all.replace(/^0+/, '');
  let point = BigInt(m[2].length - (all.length - digits.length)) + BigInt(m[4] ?? 0);
  if (scale !== undefined && digits) {
    const keep = point + BigInt(scale);
    if (keep < 0n) digits = '';
    else if (keep < digits.length) {
      const count = Number(keep);
      const rounded = BigInt(digits.slice(0, count) || '0') + (digits[count] >= '5' ? 1n : 0n);
      digits = rounded === 0n ? '' : String(rounded);
      point += BigInt(digits.length - count);
    }
  }
  return { sign: digits ? (m[1] ? -1 : 1) : 0, digits: digits.replace(/0+$/, ''), point };
}
function cmp<T extends string | number | bigint>(a: T, b: T) { return a < b ? -1 : a > b ? 1 : 0; }
function decimalOrder(a: Decimal, b: Decimal) {
  return cmp(a.sign, b.sign) || a.sign * (cmp(a.point, b.point) || cmp(a.digits, b.digits));
}
type Kind = 'number' | 'date' | 'datetime' | 'text' | 'boolean';
type Value = Decimal | string | boolean | null;
function temporal(kind: Kind, raw: string): string | null {
  const pattern = kind === 'date' ? /^\d{4}-\d\d-\d\d$/ :
    /^\d{4}-\d\d-\d\dT(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-]\d\d:?\d\d)?$/;
  if (!pattern.test(raw)) return null;
  const day = raw.slice(0, 10);
  const date = new Date(day);
  if (!Number.isFinite(+date) || !date.toISOString().startsWith(day)) return null;
  const hasZone = /(?:Z|[+-]\d\d:?\d\d)$/.test(raw);
  const wire = hasZone ? raw.replace(/([+-]\d\d)(\d\d)$/, '$1:$2') : raw + 'Z';
  const instant = kind === 'date' ? date : new Date(wire);
  if (!Number.isFinite(+instant)) return null;
  const iso = instant.toISOString();
  return iso >= '1700' && iso < '4001' ? iso.slice(0, kind === 'date' ? 10 : 19) : null;
}
function normalize(raw: Scalar, kind: Kind, scale?: number): Value {
  if (kind === 'number') return decimal(raw, scale);
  if (kind === 'boolean') return typeof raw === 'boolean' ? raw : null;
  if (typeof raw !== 'string' || raw.includes('\0')) return null;
  return kind === 'text' ? raw : temporal(kind, raw);
}
function scalarKind(value: Scalar): Kind {
  if (typeof value === 'number' || value instanceof RawNumber) return 'number';
  return typeof value === 'boolean' ? 'boolean' : 'text';
}
interface Operand { kind: Kind; value: Value; ids?: string[] }
function operand(f: FieldView, answers: Answers): Operand {
  const raw = Object.hasOwn(answers, f.name) ? answers[f.name] : null;
  const multi = f.type === 'checkboxGroup' || f.type === 'multiselect';
  if (multi || f.type === 'dropdown' || f.type === 'radio') {
    const offers = f.choices ?? [];
    const kind = multi ? 'text' : scalarKind(offers.find(c => c.value != null)?.value ?? null);
    const ids = multi ? raw : (typeof raw === 'string' && raw ? [raw] : []);
    if (!Array.isArray(ids) || !ids.length || new Set(ids).size !== ids.length) return { kind, value: null };
    const choices = ids.map(id => offers.find(c => c.id === id));
    if (choices.some(c => !c)) return { kind, value: null };
    const value = multi ? choices.map(c => c!.value ?? '').join(';') : normalize(choices[0]!.value ?? null, kind);
    return { kind, value, ids };
  }
  const kind = f.type === 'number' || f.type === 'currency' ? 'number' :
    f.type === 'checkbox' || f.type === 'toggle' ? 'boolean' :
    f.type === 'date' || f.type === 'datetime' ? f.type : 'text';
  return { kind, value: Array.isArray(raw) ? null : normalize(raw, kind, f.scale) };
}
function order(a: Value, b: Value): number | null {
  if (a === null || b === null) return null;
  if (typeof a === 'object' && typeof b === 'object') return decimalOrder(a, b);
  if (typeof a === 'string' && typeof b === 'string') return cmp(a.toLowerCase(), b.toLowerCase());
  return null;
}
const equal = (a: Value, b: Value) => a === b || order(a, b) === 0;
const zero = decimal(0)!;
function condition(c: Condition, draft: Map<string, Operand>, visible: Set<string>): boolean {
  if (c.result != null) return c.result;
  const kind = draft.get(c.field)?.kind ?? 'text';
  const get = (field: string) => visible.has(field) ? draft.get(field)?.value ?? null : null;
  const left = get(c.field);
  const op = c.operator;
  if (op === 'In' || op === 'NotIn') {
    return Array.isArray(c.value) && c.value.some(item => equal(left, normalize(item, kind))) === (op === 'In');
  }
  const expected = ['WasSelected', 'IsNull', 'IsBlank'].includes(op) ? 'boolean' : kind;
  let right: Value;
  if (c.valueField) {
    right = get(c.valueField);
    if (draft.get(c.valueField)?.kind !== expected) right = typeof right === 'string' ? normalize(right, expected) : null;
  } else right = normalize(Array.isArray(c.value) ? null : c.value ?? null, expected);
  switch (op) {
    case 'WasSelected': return [...visible].some(name => draft.get(name)?.ids?.includes(c.field)) === right;
    case 'IsNull': return (left === null) === right;
    case 'IsBlank': return (left === null || typeof left === 'string' && !left.trim()) === right;
    case 'EqualTo': return equal(left, right);
    case 'NotEqualTo': return !equal(left, right);
    case 'Contains': case 'StartsWith': case 'EndsWith': {
      if (typeof left !== 'string' || typeof right !== 'string') return false;
      const a = left.toLowerCase(), b = right.toLowerCase();
      return op === 'Contains' ? a.includes(b) : op === 'StartsWith' ? a.startsWith(b) : a.endsWith(b);
    }
  }
  const n = kind === 'number' ? order(left ?? zero, right ?? zero) : order(left, right);
  if (n === null) return false;
  switch (op) {
    case 'GreaterThan': return n > 0;
    case 'GreaterThanOrEqualTo': return n >= 0;
    case 'LessThan': return n < 0;
    case 'LessThanOrEqualTo': return n <= 0;
    default: return false;
  }
}

// The server has already checked this expression. Consume both operands even
// when a Boolean operation would normally short circuit.
function matches(logic: string, tests: boolean[]): boolean {
  const expression = logic.toLowerCase();
  if (expression === 'and' || !expression) return tests.every(Boolean);
  if (expression === 'or') return tests.some(Boolean);
  const tokens = expression.match(/\d+|and|or|[()]/g) ?? [];
  let i = 0;
  function atom(): boolean {
    const token = tokens[i++];
    if (token !== '(') return tests[Number(token) - 1] ?? false;
    const value = disjunction();
    i++;
    return value;
  }
  function conjunction() {
    let yes = atom();
    while (tokens[i] === 'and') { i++; yes = atom() && yes; }
    return yes;
  }
  function disjunction() {
    let yes = conjunction();
    while (tokens[i] === 'or') { i++; yes = conjunction() || yes; }
    return yes;
  }
  return disjunction();
}
export function visibleFields(view: ScreenView, answers: Answers): Set<string> {
  const draft = new Map(view.fields.map(f => [f.name, operand(f, answers)]));
  let visible = new Set(draft.keys());
  for (let pass = 0; pass < view.fields.length; pass++) {
    const next = new Set<string>();
    for (const f of view.fields) {
      if (!f.visible || matches(f.visible.logic, f.visible.conditions.map(c => condition(c, draft, visible)))) next.add(f.name);
    }
    if (next.size === visible.size && [...next].every(name => visible.has(name))) break;
    visible = next;
  }
  return visible;
}
