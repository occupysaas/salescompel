// Client, forms and list state for Setup → Named Credentials (Plan 104): candidate/namedCredentials and
// candidate/externalCredentials. Every call needs Modify All Data. A secret is write-only: an answer says only
// whether it is set, and nothing in this module keeps a secret value. Every message here is plain text, rendered
// with {{ }}, never as HTML.
import { api, ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import type { Request } from './flows-api.ts';

export interface SecretState { name: string; set: boolean }
export interface NamedHeader { name: string; value: string; sequence?: number }
/** One Named Credential as the server answers (CandidateNamedCredential). */
export interface NamedCredential {
  name: string; label: string; description: string;
  /** SecuredEndpoint or Legacy. */
  kind: string;
  /** Enabled or Disabled. */
  calloutStatus: string;
  generateAuthorizationHeader: boolean; allowMergeFieldsInHeader: boolean; allowMergeFieldsInBody: boolean;
  url: string; externalCredential: string; headers: NamedHeader[];
  principalType: string; protocol: string; username: string;
  revision: number;
  /** A Legacy Password credential's password, set or not; empty for any other. */
  secrets: SecretState[];
}
/** The body of a create or an update (CandidateNamedCredentialInput). */
export interface NamedCredentialInput {
  name?: string; label?: string; description?: string; kind?: string; calloutStatus?: string;
  generateAuthorizationHeader?: boolean; allowMergeFieldsInHeader?: boolean; allowMergeFieldsInBody?: boolean;
  url?: string; externalCredential?: string; headers?: NamedHeader[];
  principalType?: string; protocol?: string; username?: string;
  confirmProtocolChange?: boolean;
}
export interface ExternalParameter { type: string; name: string; value: string; sequence: number | null }
export interface ExternalPrincipal { name: string; sequence: number; permissionSet: string; secrets: SecretState[] }
/** One External Credential as the server answers (CandidateExternalCredential). */
export interface ExternalCredential {
  name: string; label: string; description: string;
  /** NoAuthentication, Basic, Custom or Oauth. */
  protocol: string;
  parameters: ExternalParameter[]; principals: ExternalPrincipal[];
  revision: number;
  /** The Named Credentials that use it. */
  usedBy: string[];
}
/** The body of a create or an update (CandidateExternalCredentialInput). */
export interface ExternalCredentialInput {
  name?: string; label?: string; description?: string; protocol?: string;
  parameters?: { type: string; name: string; value: string; sequence?: number }[];
  principals?: { name: string; sequence?: number; permissionSet?: string }[];
  confirmProtocolChange?: boolean;
}
/** Secret name to a new value, or null to clear it (CandidateCredentialSecretsInput). */
export type SecretsInput = Record<string, string | null>;

const namedPath = 'candidate/namedCredentials', externalPath = 'candidate/externalCredentials';
const enc = encodeURIComponent;

export const credentialsApi = (request: Request = api) => ({
  listNamed: () => request(namedPath) as Promise<NamedCredential[]>,
  getNamed: (name: string) => request(`${namedPath}/${enc(name)}`) as Promise<NamedCredential>,
  createNamed: (body: NamedCredentialInput) => request(namedPath, 'POST', body) as Promise<NamedCredential>,
  updateNamed: (name: string, body: NamedCredentialInput) => request(`${namedPath}/${enc(name)}`, 'PATCH', body) as Promise<NamedCredential>,
  deleteNamed: (name: string) => request(`${namedPath}/${enc(name)}`, 'DELETE'),
  /** Sets or clears a Legacy Password credential's password. */
  setNamedSecrets: (name: string, secrets: SecretsInput) => request(`${namedPath}/${enc(name)}/secrets`, 'PATCH', secrets) as Promise<NamedCredential>,
  listExternal: () => request(externalPath) as Promise<ExternalCredential[]>,
  getExternal: (name: string) => request(`${externalPath}/${enc(name)}`) as Promise<ExternalCredential>,
  createExternal: (body: ExternalCredentialInput) => request(externalPath, 'POST', body) as Promise<ExternalCredential>,
  updateExternal: (name: string, body: ExternalCredentialInput) => request(`${externalPath}/${enc(name)}`, 'PATCH', body) as Promise<ExternalCredential>,
  deleteExternal: (name: string) => request(`${externalPath}/${enc(name)}`, 'DELETE'),
  /** Sets or clears secrets of one principal of an External Credential. */
  setPrincipalSecrets: (name: string, principal: string, secrets: SecretsInput) =>
    request(`${externalPath}/${enc(name)}/principals/${enc(principal)}/secrets`, 'PATCH', secrets) as Promise<ExternalCredential>,
});
export type CredentialsApi = ReturnType<typeof credentialsApi>;

type Translate = (key: string, values?: Record<string, string | number>) => string;

/** The message a failed request shows; a 403 names the permission the page needs. */
export function credentialFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.status === 403) return t('setup.credentials.noAccess');
  return failure(e, t);
}

export const NAMED_KINDS = ['SecuredEndpoint', 'Legacy'];
export const CALLOUT_STATUSES = ['Enabled', 'Disabled'];
export const LEGACY_PROTOCOLS = ['NoAuthentication', 'Password'];
export const PRINCIPAL_TYPES = ['Anonymous', 'NamedUser'];
export const EXTERNAL_PROTOCOLS = ['NoAuthentication', 'Basic', 'Custom', 'Oauth'];
/** The parameter types an External Credential takes besides its principals; shown as their API names. */
export const PARAMETER_TYPES = ['AuthHeader', 'AuthParameter', 'AuthProtocolVariant', 'AuthProviderUrl', 'AdditionalRefreshStatusCode'];
const labelled: Record<string, string[]> = {
  kind: NAMED_KINDS, status: CALLOUT_STATUSES, protocol: [...EXTERNAL_PROTOCOLS, 'Password'], principalType: PRINCIPAL_TYPES,
};
/** A picklist value in words; a value this page doesn't know shows as it is. */
export const valueLabel = (t: Translate, group: string, value: string): string =>
  labelled[group]?.includes(value) ? t(`setup.credentials.${group}.${value}`) : value;

export const isLegacyPassword = (c: { kind: string; protocol: string }): boolean => c.kind === 'Legacy' && c.protocol === 'Password';

let lastKey = 0;
/** A key for a row of a form list, so Vue keeps each row's inputs apart. */
export const nextKey = (): number => ++lastKey;
/** The form as text without its row keys: equal texts mean no change. */
export const snapshot = (form: unknown): string => JSON.stringify(form, (key, value) => key === 'key' ? undefined : value);
/** A sequence typed in a number input: '' leaves it out. */
const sequence = (typed: string): { sequence?: number } => typed.trim() === '' ? {} : { sequence: Number(typed) };
const typed = (n: number | null | undefined): string => n === null || n === undefined ? '' : String(n);

export interface HeaderRow { key: number; name: string; value: string; sequence: string }
export interface NamedForm {
  name: string; label: string; description: string; kind: string; calloutStatus: string;
  generateAuthorizationHeader: boolean; allowMergeFieldsInHeader: boolean; allowMergeFieldsInBody: boolean;
  url: string; externalCredential: string; headers: HeaderRow[];
  principalType: string; protocol: string; username: string;
}
export const headerRow = (h?: NamedHeader): HeaderRow => ({ key: nextKey(), name: h?.name ?? '', value: h?.value ?? '', sequence: typed(h?.sequence) });
/** The form for a stored credential, or the defaults of a new one. */
export function namedForm(nc?: NamedCredential): NamedForm {
  return {
    name: nc?.name ?? '', label: nc?.label ?? '', description: nc?.description ?? '', kind: nc?.kind || 'SecuredEndpoint',
    calloutStatus: nc?.calloutStatus || 'Enabled', generateAuthorizationHeader: nc?.generateAuthorizationHeader ?? true,
    allowMergeFieldsInHeader: nc?.allowMergeFieldsInHeader ?? false, allowMergeFieldsInBody: nc?.allowMergeFieldsInBody ?? false,
    url: nc?.url ?? '', externalCredential: nc?.externalCredential ?? '', headers: (nc?.headers ?? []).map(headerRow),
    principalType: nc?.principalType || 'Anonymous', protocol: nc?.protocol || 'NoAuthentication', username: nc?.username ?? '',
  };
}
/** The body that saves form. An update replaces the whole credential, so it sends every field of its kind; the
 * name goes only into a create (a credential can't be renamed). confirmProtocolChange is never set here. */
export function namedInput(f: NamedForm, create: boolean): NamedCredentialInput {
  const out: NamedCredentialInput = {
    ...(create ? { name: f.name.trim() } : {}), label: f.label, description: f.description, kind: f.kind, calloutStatus: f.calloutStatus,
    generateAuthorizationHeader: f.generateAuthorizationHeader, allowMergeFieldsInHeader: f.allowMergeFieldsInHeader,
    allowMergeFieldsInBody: f.allowMergeFieldsInBody, url: f.url,
  };
  if (f.kind === 'Legacy') return { ...out, principalType: f.principalType, protocol: f.protocol, username: f.username };
  return { ...out, externalCredential: f.externalCredential, headers: f.headers.map(h => ({ name: h.name, value: h.value, ...sequence(h.sequence) })) };
}
/** Whether saving form clears the stored password: the stored credential is Legacy Password and form is not. */
export const passwordCleared = (stored: NamedCredential | null, f: NamedForm): boolean =>
  !!stored && isLegacyPassword(stored) && !isLegacyPassword(f);

export interface ParameterRow { key: number; type: string; name: string; value: string; sequence: string }
export interface PrincipalRow { key: number; name: string; sequence: string; permissionSet: string }
export interface ExternalForm { name: string; label: string; description: string; protocol: string; parameters: ParameterRow[]; principals: PrincipalRow[] }
export const parameterRow = (p?: ExternalParameter): ParameterRow =>
  ({ key: nextKey(), type: p?.type || 'AuthParameter', name: p?.name ?? '', value: p?.value ?? '', sequence: typed(p?.sequence) });
export const principalRow = (p?: ExternalPrincipal): PrincipalRow =>
  ({ key: nextKey(), name: p?.name ?? '', sequence: typed(p?.sequence), permissionSet: p?.permissionSet ?? '' });
export function externalForm(ec?: ExternalCredential): ExternalForm {
  return {
    name: ec?.name ?? '', label: ec?.label ?? '', description: ec?.description ?? '', protocol: ec?.protocol || 'NoAuthentication',
    parameters: (ec?.parameters ?? []).map(parameterRow), principals: (ec?.principals ?? []).map(principalRow),
  };
}
export function externalInput(f: ExternalForm, create: boolean): ExternalCredentialInput {
  return {
    ...(create ? { name: f.name.trim() } : {}), label: f.label, description: f.description, protocol: f.protocol,
    parameters: f.parameters.map(p => ({ type: p.type, name: p.name, value: p.value, ...sequence(p.sequence) })),
    principals: f.principals.map(p => ({ name: p.name, ...sequence(p.sequence), ...(p.permissionSet.trim() ? { permissionSet: p.permissionSet } : {}) })),
  };
}
/** Whether saving form clears every principal's secrets: the stored protocol changes. */
export const secretsCleared = (stored: ExternalCredential | null, f: ExternalForm): boolean => !!stored && stored.protocol !== f.protocol;
/** A principal name as the server matches it (internal/credentials foldKey): A-Z folded, every other letter as typed. */
const principalKey = (name: string): string => name.replace(/[A-Z]/g, c => c.toLowerCase());
/** The stored principals with a secret set that form drops; the server deletes their secrets, so saving asks first. */
export const droppedWithSecrets = (stored: ExternalCredential | null, f: ExternalForm): string[] =>
  (stored?.principals ?? []).filter(p => p.secrets.some(s => s.set) && !f.principals.some(r => principalKey(r.name) === principalKey(p.name))).map(p => p.name);

// The secret names each kind of owner holds, as the server stores them (internal/platform/credentials_write_secrets.go,
// fixedSecrets): 'Password' is a Legacy Password Named Credential's. A Custom principal's names are free, under the
// parser's name rule (internal/credentials/parse.go, nameRule), and none may be an AuthParameter's name.
const fixedSecrets: Record<string, string[]> = {
  NoAuthentication: [], Basic: ['Username', 'Password'], Oauth: ['ClientId', 'ClientSecret'], Password: ['Password'],
};
export const SECRET_NAME = /^[A-Za-z][A-Za-z0-9_]{0,254}$/;
/** The fixed secret names of protocol; null for Custom, whose names the admin chooses. */
export const fixedSecretNames = (protocol: string): string[] | null => protocol === 'Custom' ? null : fixedSecrets[protocol] ?? [];
export const sameName = (a: string, b: string): boolean => a.toLowerCase() === b.toLowerCase();
/** The rows the secrets modal shows: each fixed name with its state, or for Custom every secret the answer lists. */
export function secretRows(names: string[] | null, states: SecretState[]): SecretState[] {
  if (!names) return states.map(s => ({ name: s.name, set: s.set }));
  return names.map(name => ({ name, set: states.some(s => s.set && sameName(s.name, name)) }));
}
/** What the secrets modal saves through: its fixed names (null for Custom), the states of the last answer, the
 * names a Custom secret may not take, and the write, which answers the new states. */
export interface SecretTarget {
  names: string[] | null;
  states: SecretState[];
  reserved: string[];
  save: (secrets: SecretsInput) => Promise<SecretState[]>;
}

/** Both lists of the page, in the order the server answers. */
export class CredentialListState {
  named: NamedCredential[] = []; external: ExternalCredential[] = [];
  loading = false; error = '';
  private version = 0;
  private api: CredentialsApi; private t: Translate;
  constructor(api: CredentialsApi, t: Translate) { this.api = api; this.t = t; }
  /** refresh keeps the rows on screen while loading (after a modal closed); a failure removes them. */
  async load(refresh = false): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    if (!refresh) { this.named = []; this.external = []; }
    try {
      const [named, external] = await Promise.all([this.api.listNamed(), this.api.listExternal()]);
      if (version === this.version) { this.named = named; this.external = external; }
    } catch (e) {
      if (version === this.version) { this.named = []; this.external = []; this.error = credentialFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
}
