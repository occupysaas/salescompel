// Client for the flow run log (candidate/flowFailures) and who gets flow error emails (candidate/flowErrorEmail).
// All of it needs Modify All Data.
import { api } from '../api.ts';
import type { Request } from './flows-api.ts';

/** What started the interview; email-delivery is an email of the flow that could not be sent. */
export const SOURCES = ['api', 'before-save', 'after-save', 'before-delete', 'scheduled-path', 'schedule', 'screen', 'email-delivery'] as const;
/** What became of the error email; '' when none was queued. */
export const EMAIL_STATUSES = ['', 'queued', 'off', 'no-recipient', 'capped'] as const;

/** One failed flow interview (CandidateFlowFailure). Values an entry doesn't have are ''. */
export interface FlowFailure {
  id: string;
  flow: string;
  version: number;
  element: string;
  elementKind: string;
  code: string;
  message: string;
  source: typeof SOURCES[number];
  recordId: string;
  runAs: string;
  runAsName: string;
  interviewGuid: string;
  emailStatus: typeof EMAIL_STATUSES[number];
  failedAt: string;
}
/** One page of the log, newest first; more says whether older entries follow. */
export interface FlowFailurePage { items: FlowFailure[]; more: boolean }

const base = 'candidate/flowFailures', errorEmail = 'candidate/flowErrorEmail';
const recipientsOf = (body: unknown) => (body as { recipients: string[] }).recipients;
export const flowFailuresApi = (request: Request = api) => ({
  /** The page after the entry before, or the first one. */
  list: (flow = '', before = '') => {
    const query = new URLSearchParams({ ...(flow ? { flow } : {}), ...(before ? { before } : {}) }).toString();
    return request(query ? `${base}?${query}` : base) as Promise<FlowFailurePage>;
  },
  /** One entry; 404 when it is gone. */
  get: (id: string) => request(`${base}/${encodeURIComponent(id)}`) as Promise<FlowFailure>,
  remove: async (id: string) => { await request(`${base}/${encodeURIComponent(id)}`, 'DELETE'); },
  /** An empty list means the user who last modified the flow. */
  recipients: async () => recipientsOf(await request(errorEmail)),
  setRecipients: async (recipients: string[]) => recipientsOf(await request(errorEmail, 'PUT', { recipients })),
});
export type FlowFailuresApi = ReturnType<typeof flowFailuresApi>;
