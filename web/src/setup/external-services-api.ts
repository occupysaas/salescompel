// Client, forms and list state for Setup → External Services (Plan 105): candidate/externalServices. Every call needs
// Modify All Data. The types mirror the server's JSON views (internal/platform/http_external_services_view.go and
// http_external_services.go). No message here quotes a document or a sample: issues carry the server's code, JSON
// pointer and text, which hold no value. Every message is plain text, rendered with {{ }}, never as HTML.
import { api, apiBlob, ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import type { Request } from './flows-api.ts';

/** One row of the list (serviceSummaryView). */
export interface ServiceSummary {
  name: string; label: string; description: string; namedCredential: string;
  /** Complete or Incomplete. */
  status: string;
  /** Custom, SchemaInferred (an HTTP Callout) or Standard. */
  providerType: string;
  systemVersion: number; sourceVersion: string; sourceFormat: string;
  operations: number; activeOperations: number;
}
export interface ServiceInput { name: string; flowName: string; in: string; type: string; required: boolean }
export interface ServiceOutput { name: string; type: string }
/** label is the operationId as the document gives it (an HTTP Callout's action label), or empty. */
export interface ServiceOperation { name: string; label: string; method: string; path: string; active: boolean; inputs: ServiceInput[]; outputs: ServiceOutput[] }
export interface ServiceField { name: string; flowName: string; type: string; required: boolean }
export interface ServiceType { name: string; fields: ServiceField[]; mapType: string | null }
export interface ServiceNote { code: string; pointer: string; text: string }
/** One registration (serviceDetailView). */
export interface ServiceDetail {
  name: string; label: string; description: string; namedCredential: string; status: string; providerType: string;
  systemVersion: number; sourceVersion: string; sourceFormat: string; activeOperations: number;
  serviceBinding: string | null; revision: number;
  operations: ServiceOperation[]; types: ServiceType[]; notes: ServiceNote[]; warnings: ServiceNote[];
}
/** One reason a body is not taken (serviceIssue). */
export interface ServiceIssue { code: string; pointer: string; message: string }
export interface ServiceValidation {
  valid: boolean; sourceVersion: string; sourceFormat: string;
  errors: ServiceIssue[]; warnings: ServiceNote[]; notes: ServiceNote[];
  /** The media types the document needs mapped; empty when it needs no mapping. */
  mediaTypes: string[];
  operations: ServiceOperation[];
}
export interface ServiceInference { valid: boolean; errors: ServiceIssue[]; document: string | null; operations: ServiceOperation[]; types: ServiceType[] }
export interface CalloutQuery { name: string; type: string; required: boolean }
/** The HTTP Callout form (calloutBody). */
export interface CalloutBody {
  label: string; method: string; path: string; query: CalloutQuery[];
  requestSample?: string | null; responseSample: string;
  /** "request" or "response" and the JSON pointer of a scalar in that sample, to one of CALLOUT_TYPES. */
  overrides?: Record<string, string>;
}
/** A create, update or validate body (serviceBody): a field left out is not given. */
export interface ServiceBody {
  name?: string; label?: string; description?: string; namedCredential?: string; status?: string;
  schema?: string; serviceBinding?: string; operations?: { name: string; active: boolean }[]; httpCallout?: CalloutBody;
}

const path = 'candidate/externalServices';
const enc = encodeURIComponent;
type Blob_ = (path: string) => Promise<Blob>;

export const externalServicesApi = (request: Request = api, blob: Blob_ = apiBlob) => ({
  list: () => request(path) as Promise<ServiceSummary[]>,
  get: (name: string) => request(`${path}/${enc(name)}`) as Promise<ServiceDetail>,
  create: (body: ServiceBody) => request(path, 'POST', body) as Promise<ServiceDetail>,
  update: (name: string, body: ServiceBody) => request(`${path}/${enc(name)}`, 'PATCH', body) as Promise<ServiceDetail>,
  remove: (name: string) => request(`${path}/${enc(name)}`, 'DELETE'),
  validate: (body: ServiceBody) => request(`${path}/validate`, 'POST', body) as Promise<ServiceValidation>,
  infer: (name: string, httpCallout: CalloutBody) => request(`${path}/httpCallout/infer`, 'POST', { name, httpCallout }) as Promise<ServiceInference>,
  /** The Named Credentials a registration may name. */
  namedCredentials: async () => ((await request('candidate/namedCredentials')) as { name: string }[]).map(n => n.name),
  /** The original document ('source') or the converted 3.2 document ('document'), with the session's token. */
  download: (name: string, which: 'source' | 'document') => blob(`${path}/${enc(name)}/${which}`),
});
export type ExternalServicesApi = ReturnType<typeof externalServicesApi>;

type Translate = (key: string, values?: Record<string, string | number>) => string;

/** The message a failed request shows; a 403 names the permission the page needs. */
export function serviceFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.status === 403) return t('setup.externalServices.noAccess');
  return failure(e, t);
}
/** A refused delete: the deploy's flow guard answers 400 while a flow uses the registration. */
export function deleteFailure(e: unknown, t: Translate, name: string): string {
  if (e instanceof ApiError && e.status === 400) return t('setup.externalServices.inUse', { name });
  return serviceFailure(e, t);
}

export const MEDIA_TARGETS = ['application/json', 'application/x-www-form-urlencoded', 'text/plain'];
export const CALLOUT_METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'];
/** The methods that take a sample request body. */
export const BODY_METHODS = ['POST', 'PUT', 'PATCH', 'DELETE'];
export const CALLOUT_TYPES = ['String', 'Integer', 'Double', 'Boolean'];
const labelled: Record<string, string[]> = { status: ['Complete', 'Incomplete'], provider: ['Custom', 'SchemaInferred', 'Standard'] };
/** A value in words; a value this page doesn't know shows as it is. */
export const valueLabel = (t: Translate, group: string, value: string): string =>
  labelled[group]?.includes(value) ? t(`setup.externalServices.${group}.${value}`) : value;
export const isCallout = (s: { providerType: string }): boolean => s.providerType === 'SchemaInferred';
export const editPath = (s: { name: string; providerType: string }): string =>
  `/setup/${isCallout(s) ? 'http-callouts' : 'external-services'}/${enc(s.name)}/edit`;

/** The serviceBinding text of a media type map; '' for an empty map. */
export function bindingText(map: Record<string, string>): string {
  const chosen = Object.fromEntries(Object.entries(map).filter(([, v]) => v));
  return Object.keys(chosen).length ? JSON.stringify({ compatibleMediaTypes: chosen }) : '';
}
/** The media type map of a stored serviceBinding; {} when it holds none. */
export function bindingMap(text: string | null | undefined): Record<string, string> {
  try {
    const map = (JSON.parse(text ?? '') as { compatibleMediaTypes?: unknown }).compatibleMediaTypes;
    if (!map || typeof map !== 'object') return {};
    return Object.fromEntries(Object.entries(map).filter((e): e is [string, string] => typeof e[1] === 'string'));
  } catch { return {}; }
}

/** An issue, a warning or a note as one shown row. */
export interface IssueRow { code: string; pointer: string; text: string }
export const issueRows = (items: (ServiceIssue | ServiceNote)[]): IssueRow[] =>
  items.map(i => ({ code: i.code, pointer: i.pointer, text: 'message' in i ? i.message : i.text }));

let lastKey = 0;
/** A key for a row of a form list, so Vue keeps each row's inputs apart. */
export const nextKey = (): number => ++lastKey;
/** The form as text without its row keys: equal texts mean no change. */
export const snapshot = (form: unknown): string => JSON.stringify(form, (key, value) => key === 'key' ? undefined : value);

const pointerPart = (key: string) => key.replace(/~/g, '~0').replace(/\//g, '~1');
/** The places of a sample whose type an override may change: every scalar, an array through its first element
 * only, as "<prefix>/<JSON pointer>" ("response" alone for a body that is one scalar). A sample that is not JSON
 * has none. Only names of properties go into a place, never a value. */
export function samplePlaces(prefix: string, sample: string): string[] {
  let value: unknown;
  try { value = JSON.parse(sample); } catch { return []; }
  const out: string[] = [];
  const walk = (v: unknown, at: string, depth: number) => {
    if (depth > 15) return;
    if (Array.isArray(v)) { if (v.length) walk(v[0], `${at}/0`, depth + 1); return; }
    if (v && typeof v === 'object') { for (const [k, child] of Object.entries(v)) walk(child, `${at}/${pointerPart(k)}`, depth + 1); return; }
    out.push(at);
  };
  walk(value, prefix, 0);
  return out;
}

/** The New and Edit External Service form; binding maps a media type of the document to one of MEDIA_TARGETS. */
export interface ServiceForm { name: string; label: string; description: string; namedCredential: string; schema: string; binding: Record<string, string> }
/** The form of a stored registration, or a blank one. The stored document is not loaded: an empty text keeps it. */
export const serviceForm = (d?: ServiceDetail): ServiceForm => ({
  name: d?.name ?? '', label: d?.label ?? '', description: d?.description ?? '', namedCredential: d?.namedCredential ?? '',
  schema: '', binding: bindingMap(d?.serviceBinding),
});
/** The body of a validate or a save of form. The name goes into a create and into every validate (an update
 * preview); a save of an edit leaves it out (a registration can't be renamed). A stored binding that the form
 * empties is sent as '' so the update drops it. */
export function serviceBody(f: ServiceForm, opts: { create: boolean; validate?: boolean; storedBinding?: boolean; operations?: { name: string; active: boolean }[] }): ServiceBody {
  const binding = bindingText(f.binding);
  return {
    ...(opts.create || opts.validate ? { name: f.name.trim() } : {}),
    label: f.label, description: f.description, namedCredential: f.namedCredential,
    ...(opts.create || f.schema.trim() ? { schema: f.schema } : {}),
    ...(binding || opts.storedBinding ? { serviceBinding: binding } : {}),
    ...(opts.operations ? { operations: opts.operations.map(o => ({ name: o.name, active: o.active })) } : {}),
  };
}

export interface QueryRow { key: number; name: string; type: string; required: boolean }
/** The New and Edit HTTP Callout form. overrides maps a place of a sample (samplePlaces) to one of CALLOUT_TYPES.
 * actionLabel, not shown, is a stored action label that differs from the registration's label, else empty. */
export interface CalloutForm {
  name: string; label: string; actionLabel: string; namedCredential: string; method: string; path: string; query: QueryRow[];
  requestSample: string; responseSample: string; overrides: Record<string, string>;
}
export const queryRow = (q?: CalloutQuery): QueryRow => ({ key: nextKey(), name: q?.name ?? '', type: q?.type || 'String', required: q?.required ?? false });
/** The form of a stored HTTP Callout: its one operation's method, path and query inputs. The samples are not
 * stored, so they start empty. A create sets the action label to the registration's label; one that differs
 * (a deployed registration) is kept as actionLabel, so that a save keeps the operation's name. */
export function calloutForm(d?: ServiceDetail): CalloutForm {
  const op = d?.operations[0];
  return {
    name: d?.name ?? '', label: d?.label ?? '', actionLabel: op?.label && op.label !== d?.label ? op.label : '',
    namedCredential: d?.namedCredential ?? '',
    method: op && CALLOUT_METHODS.includes(op.method.toUpperCase()) ? op.method.toUpperCase() : 'GET', path: op?.path ?? '/',
    query: (op?.inputs ?? []).filter(i => i.in === 'query')
      .map(i => queryRow({ name: i.name, type: CALLOUT_TYPES.includes(i.type) ? i.type : 'String', required: i.required })),
    requestSample: '', responseSample: '', overrides: {},
  };
}
export const takesBody = (method: string): boolean => BODY_METHODS.includes(method);
/** The places of form's samples whose type may be changed. */
export const overridePlaces = (f: CalloutForm): string[] =>
  [...(takesBody(f.method) ? samplePlaces('request', f.requestSample) : []), ...samplePlaces('response', f.responseSample)];
/** The httpCallout of form: the request sample only for a method that takes one, and only the overrides chosen
 * for a place the samples still have. */
export function calloutBody(f: CalloutForm): CalloutBody {
  const places = new Set(overridePlaces(f));
  const overrides = Object.fromEntries(Object.entries(f.overrides).filter(([k, v]) => v && places.has(k)));
  return {
    label: f.actionLabel || f.label, method: f.method, path: f.path, query: f.query.map(q => ({ name: q.name, type: q.type, required: q.required })),
    ...(takesBody(f.method) && f.requestSample.trim() ? { requestSample: f.requestSample } : {}),
    responseSample: f.responseSample,
    ...(Object.keys(overrides).length ? { overrides } : {}),
  };
}
/** The save body of form: the action label is the registration's label too, unless the form keeps another. */
export const calloutServiceBody = (f: CalloutForm, create: boolean): ServiceBody =>
  ({ ...(create ? { name: f.name.trim() } : {}), label: f.label, namedCredential: f.namedCredential, httpCallout: calloutBody(f) });

/** The list of the page, in the order the server answers. */
export class ServiceListState {
  rows: ServiceSummary[] = [];
  loading = false; error = '';
  private version = 0;
  private api: ExternalServicesApi; private t: Translate;
  constructor(api: ExternalServicesApi, t: Translate) { this.api = api; this.t = t; }
  /** refresh keeps the rows on screen while loading (after a modal closed); a failure removes them. */
  async load(refresh = false): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    if (!refresh) this.rows = [];
    try {
      const rows = await this.api.list();
      if (version === this.version) this.rows = rows;
    } catch (e) {
      if (version === this.version) { this.rows = []; this.error = serviceFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
}

/** Saves blob as a file named filename, as the notes list does. */
export function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a'); a.href = url; a.download = filename; document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}
