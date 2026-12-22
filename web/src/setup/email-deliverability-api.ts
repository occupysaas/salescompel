// Client and state for Setup → Email access (candidate/emailDeliverability): which email may leave the
// organization, and whether the operator set up a mailbox for bounces. Reading and changing it needs Modify All Data.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { api, ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import type { Request } from './flows-api.ts';

/** The access levels, from the most closed to the most open. */
export const ACCESS_LEVELS = ['none', 'system', 'all'] as const;
export type AccessLevel = typeof ACCESS_LEVELS[number];
export interface EmailDeliverability { accessLevel: AccessLevel; bounceMailbox: boolean }

type Translate = (key: string, values?: Record<string, string | number>) => string;
const path = 'candidate/emailDeliverability';

export const emailDeliverabilityApi = (request: Request = api) => ({
  get: () => request(path) as Promise<EmailDeliverability>,
  set: (level: AccessLevel) => request(path, 'PUT', { accessLevel: level }) as Promise<EmailDeliverability>,
});
export type EmailDeliverabilityApi = ReturnType<typeof emailDeliverabilityApi>;

/** Whether choosing next would let less email out than the stored level does. */
export const lowers = (stored: AccessLevel, next: AccessLevel): boolean => ACCESS_LEVELS.indexOf(next) < ACCESS_LEVELS.indexOf(stored);
export const levelKey = (level: AccessLevel): string => `setup.emailDeliverability.level.${level}`;
export const explainKey = (level: AccessLevel): string => `setup.emailDeliverability.explain.${level}`;

/** The message a failed request shows; a 403 names the permission the page needs. */
export function deliverabilityFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.status === 403) return t('setup.emailDeliverability.noAccess');
  return failure(e, t);
}

export class EmailDeliverabilityState {
  /** null until loaded. */
  settings: EmailDeliverability | null = null;
  loading = false; error = ''; saving = false; saveError = '';
  private api: EmailDeliverabilityApi; private t: Translate;
  constructor(api: EmailDeliverabilityApi, t: Translate) { this.api = api; this.t = t; }

  async load(): Promise<void> {
    this.loading = true; this.error = '';
    try { this.settings = await this.api.get(); }
    catch (e) { this.settings = null; this.error = deliverabilityFailure(e, this.t); }
    finally { this.loading = false; }
  }
  /** Stores the level; true when stored. A refusal keeps the old settings and sets saveError. */
  async save(level: AccessLevel): Promise<boolean> {
    if (this.saving) return false;
    this.saving = true; this.saveError = '';
    try { this.settings = await this.api.set(level); return true; }
    catch (e) { this.saveError = deliverabilityFailure(e, this.t); return false; }
    finally { this.saving = false; }
  }
}
