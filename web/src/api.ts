import { parseBody, serializeBody } from "./records/fields.ts";
import { accessToken, refreshAfterUnauthorized, endSession, SessionError, ThrottledError } from "./session.ts";
import type { ScreenRun, FieldError } from './flows/screen-flows-api.ts';
export class ApiError extends Error {
  status: number;
  code: string;
  fields: string[];
  filterIndex?: number;
  screenRun?: ScreenRun;
  screenFields?: FieldError[];
  /** Seconds to wait, on a 429 only. */
  retryAfter?: number;
  /** Formula problems from candidate/validationRules and candidate/formulaFields ({message, problems} bodies). */
  problems?: { message: string; line: number; col: number }[];
  /** The records a save duplicates, on DUPLICATES_DETECTED. */
  duplicates?: DuplicateWarning;
  /** Why the support check refused a flow version, from a candidate/flows activation's 409 FLOW_NOT_SUPPORTED body. */
  flowReport?: { supported: boolean; reasons: { element: string; name: string; code: string; message: string }[] };
  /** Why the support check refused an assignment rule, from a candidate/assignmentRules activation's 409 ASSIGNMENT_RULE_NOT_SUPPORTED body. */
  assignmentReport?: { runs: boolean; reasons: AssignmentReason[]; warnings: AssignmentReason[] };
  /** Support findings returned when workflow activation is refused. */
  workflowReport?: import('./setup/workflow-rules-api.ts').WorkflowReport;
  constructor(status: number, code: string, fields: string[] = [], filterIndex?: number) {
    super(code);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.fields = fields;
    this.filterIndex = filterIndex;
  }
}
export interface AssignmentReason { rule: string; entry: number; code: string; message: string }
/** What a duplicate rule found: its message, whether the save may go on, and the existing records. */
export interface DuplicateWarning {
  message: string;
  allowSave: boolean;
  records: { id: string; object: string; name: string }[];
}
/** Reads the duplicateResult member of a DUPLICATES_DETECTED error. */
export function duplicateWarning(result: unknown): DuplicateWarning | undefined {
  if (!result || typeof result !== 'object') return undefined;
  const r = result as { allowSave?: unknown; errorMessage?: unknown; matchResults?: unknown };
  const records: DuplicateWarning['records'] = [];
  for (const match of Array.isArray(r.matchResults) ? r.matchResults : []) {
    for (const found of Array.isArray(match?.matchRecords) ? match.matchRecords : []) {
      const record = found?.record;
      if (typeof record?.Id !== 'string' || records.some(known => known.id === record.Id)) continue;
      const object = typeof record.attributes?.type === 'string' ? record.attributes.type : String(match.entityType ?? '');
      records.push({ id: record.Id, object, name: typeof record.Name === 'string' && record.Name ? record.Name : record.Id });
    }
  }
  return { message: typeof r.errorMessage === 'string' ? r.errorMessage : '', allowSave: r.allowSave === true, records };
}
function throttled(refusal: ThrottledError): ApiError {
  const error = new ApiError(429, "REQUEST_LIMIT_EXCEEDED");
  error.retryAfter = refusal.retryAfter;
  return error;
}
export interface ObjectSummary {
  name: string;
  label: string;
  labelPlural: string;
  createable: boolean;
  queryable: boolean;
  searchable?: boolean;
}
export interface PicklistValue {
  active: boolean;
  defaultValue: boolean;
  label: string;
  value: string;
}
export interface Field {
  name: string;
  label?: string;
  type: string;
  nillable: boolean;
  defaultedOnCreate?: boolean;
  createable: boolean;
  updateable: boolean;
  length: number;
  precision?: number;
  scale?: number;
  digits?: number;
  picklistValues?: PicklistValue[];
  restrictedPicklist?: boolean;
  referenceTo?: string[];
  relationshipName?: string | null;
  sortable?: boolean;
  filterable?: boolean;
  autoNumber?: boolean;
  compoundFieldName?: string | null;
  defaultValue?: unknown;
  /** A formula field (describe's calculated). */
  calculated?: boolean;
  /** The source of a default-value formula (Plan 64). */
  defaultValueFormula?: string | null;
  calculatedFormula?: string | null;
  nameField?: boolean;
}
export interface Description {
  recordTypeInfos?: import('./records/record-type.ts').RecordTypeInfo[];
  updateable?: boolean;
  deletable?: boolean;
  name: string;
  label?: string;
  labelPlural?: string;
  createable?: boolean;
  fields: Field[];
}
export type RecordData = Record<string, unknown>;
const autoAssign = "sforce-auto-assign";
/**
 * The caller's extra headers for a request, without Authorization (the session's token always wins).
 * A write that doesn't name Sforce-Auto-Assign sends FALSE, so the app never runs a Lead assignment
 * rule unless a form asks for it (D76-12); the REST default would be TRUE.
 */
function extraHeaders(method: string, headers: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [name, value] of Object.entries(headers)) if (name.toLowerCase() !== "authorization") out[name] = value;
  const read = method.toUpperCase() === "GET" || method.toUpperCase() === "HEAD";
  if (!read && !Object.keys(out).some(name => name.toLowerCase() === autoAssign)) out["Sforce-Auto-Assign"] = "FALSE";
  return out;
}
export async function api<T>(
  path: string,
  method = "GET",
  data?: unknown,
  signal?: AbortSignal,
  headers: Record<string, string> = {},
): Promise<T> {
  try {
    const extra = extraHeaders(method, headers);
    let token = await accessToken();
    for (let attempt = 0; attempt < 2; attempt++) {
      const response = await fetch(`/services/data/v65.0/${path}`, {
        method, signal,
        headers: {
          Authorization: `Bearer ${token}`,
          ...(data !== undefined ? { "Content-Type": "application/json" } : {}),
          ...extra,
        },
        body: data !== undefined ? serializeBody(data) : undefined,
      });
      if (response.status === 401 && attempt === 0) {
        token = await refreshAfterUnauthorized(token);
        continue;
      }
      if (response.status === 429) throw new ThrottledError(response);
      if (!response.ok) {
        if (response.status === 401) endSession();
        let code = "REQUEST_FAILED";
        let fields: string[] = [];
        let filterIndex: number | undefined;
        let reportMessage: string | undefined;
        let problems: ApiError['problems'];
        let flowReport: ApiError['flowReport'];
        let workflowReport: ApiError['workflowReport'];
        let assignmentReport: ApiError['assignmentReport'];
        let duplicates: ApiError['duplicates'];
        let screenRun: ScreenRun | undefined;
        let screenFields: FieldError[] | undefined;
        try {
          const screenFlow = path.startsWith('candidate/screenFlows/');
          // A stale screen may carry exact decimal defaults and visibility operands.
          const errors = screenFlow ? parseBody(await response.text()) : await response.json();
          if (screenFlow && !Array.isArray(errors)) {
            if (response.status === 409 && errors?.errorCode === 'STALE_REVISION' && errors.run) {
              code = errors.errorCode;
              screenRun = errors.run;
            }
            if (response.status === 400 && errors?.errorCode === 'INVALID_ANSWERS' && Array.isArray(errors.fields)) {
              code = errors.errorCode;
              screenFields = errors.fields;
            }
          }
          if (errors?.[0]?.errorCode === 'DUPLICATES_DETECTED') duplicates = duplicateWarning(errors[0].duplicateResult);
          // Validation rule and formula field saves answer a formula error with {message, problems}.
          if (/^candidate\/(?:validationRules|formulaFields)(?:\/|\?|$)/.test(path) && errors && !Array.isArray(errors) && typeof errors.message === 'string') {
            code = 'INVALID_FORMULA'; reportMessage = errors.message;
            problems = Array.isArray(errors.problems) ? errors.problems : [];
          }
          // A refused flow activation answers with {errorCode, message, report}.
          if (/^candidate\/flows(?:\/|\?|$)/.test(path) && errors && !Array.isArray(errors) && typeof errors.errorCode === 'string') {
            code = errors.errorCode;
            if (typeof errors.message === 'string') reportMessage = errors.message;
            if (typeof errors.report?.supported === 'boolean' && Array.isArray(errors.report.reasons)) flowReport = errors.report;
          }
          if (response.status === 409 && path.startsWith('candidate/workflowRules/') && errors?.errorCode === 'WORKFLOW_RULE_NOT_SUPPORTED') {
            code = errors.errorCode;
            if (Array.isArray(errors.report?.reasons)) workflowReport = errors.report;
          }
          // A refused assignment rule activation answers 409 with {errorCode, message, report}.
          if (response.status === 409 && /^candidate\/assignmentRules(?:\/|\?|$)/.test(path) && errors && !Array.isArray(errors) && typeof errors.errorCode === 'string') {
            code = errors.errorCode;
            if (typeof errors.message === 'string') reportMessage = errors.message;
            if (typeof errors.report?.runs === 'boolean' && Array.isArray(errors.report.reasons) && Array.isArray(errors.report.warnings)) assignmentReport = errors.report;
          }
          if (typeof errors[0]?.errorCode === "string") code = errors[0].errorCode;
          if (/^candidate\/(?:reports|dashboards|analytics|leads|validationRules|formulaFields|flows|flowFailures|workflowRules|flowErrorEmail|emailDeliverability|listEmails|namedCredentials|externalCredentials|externalServices)(?:\/|\?|$)/.test(path) && typeof errors[0]?.message === 'string') reportMessage = errors[0].message;
          // A refused email send answers with action results; the sender sees the first reason.
          const action = path === 'actions/standard/emailSimple' && Array.isArray(errors) ? errors[0]?.errors?.[0] : undefined;
          if (typeof action?.message === 'string') { reportMessage = action.message; if (typeof action.statusCode === 'string') code = action.statusCode; }
          if (path === 'sobjects/CampaignMember' && method === 'POST' && code === 'DUPLICATE_VALUE' && errors[0]?.message === 'Already a campaign member.') reportMessage = errors[0].message;
          // Retain only the index from the fixed list-view validation template.
          // Other routes can include private values; their raw messages stay here.
          const match = code === 'FIELD_INTEGRITY_EXCEPTION' && typeof errors[0]?.message === 'string'
            ? /^Invalid list view filter ([1-9]|10)$/.exec(errors[0].message) : null;
          if (match) filterIndex = Number(match[1]);
          if (Array.isArray(errors[0]?.fields)) fields = errors[0].fields.filter((f: unknown) => typeof f === "string");
        } catch {}
        const error = new ApiError(response.status, code, fields, filterIndex);
        if (screenRun) error.screenRun = screenRun;
        if (screenFields) error.screenFields = screenFields;
        if (reportMessage) error.message = reportMessage;
        if (problems) error.problems = problems;
        if (flowReport) error.flowReport = flowReport;
        if (workflowReport) error.workflowReport = workflowReport;
        if (assignmentReport) error.assignmentReport = assignmentReport;
        if (duplicates) error.duplicates = duplicates;
        throw error;
      }
      return response.status === 204 ? undefined as T : parseBody(await response.text()) as T;
    }
    throw new ApiError(401, "SESSION_EXPIRED");
  } catch (error) {
    if (error instanceof SessionError) throw new ApiError(401, "SESSION_EXPIRED");
    if (error instanceof ThrottledError) throw throttled(error);
    throw error;
  }
}
export const apiBase = "/services/data/v65.0/";
// Fetches a binary body (an attachment or file version) with the session token.
export async function apiBlob(path: string): Promise<Blob> {
  try {
    let token = await accessToken();
    for (let attempt = 0; attempt < 2; attempt++) {
      const response = await fetch(`${apiBase}${path}`, { headers: { Authorization: `Bearer ${token}` } });
      if (response.status === 401 && attempt === 0) { token = await refreshAfterUnauthorized(token); continue; }
      if (response.status === 429) throw new ThrottledError(response);
      if (!response.ok) {
        if (response.status === 401) endSession();
        throw new ApiError(response.status, "REQUEST_FAILED");
      }
      return await response.blob();
    }
    throw new ApiError(401, "SESSION_EXPIRED");
  } catch (error) {
    if (error instanceof SessionError) throw new ApiError(401, "SESSION_EXPIRED");
    if (error instanceof ThrottledError) throw throttled(error);
    throw error;
  }
}
