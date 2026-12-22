import { api } from '../api.ts';

// A list email (Plan 80, D80-16, D80-20): one template sent to people chosen in a Contact or Lead list.
export const RECIPIENT_STATUSES = ['pending', 'queued', 'sent', 'failed', 'skipped', 'unknown'] as const;
export const SKIP_REASONS = ['not-found', 'no-address', 'opted-out', 'bounced', 'not-eligible', 'sender', 'access-level', 'error'] as const;
export const LIST_STATUSES = ['Running', 'Sent'] as const;

export interface ListEmailView {
  id: string; requestId: string; object: string; templateId: string; createdById: string; createdDate: string;
  status: string; total: number; pending: number; queued: number; sent: number; failed: number; skipped: number; unknown: number;
}
export interface ListEmailRecipient { id: string; status: string; reason: string | null }
export interface ListEmailDetail extends ListEmailView { recipients: ListEmailRecipient[] }
export interface ListEmailInput { requestId: string; object: string; templateId: string; recipientIds: string[] }
export interface ListEmailSummary { toSend: number; skipped: { reason: string; count: number }[]; failed: number; unknown: number }

type Request = <T>(path: string, method?: string, data?: unknown) => Promise<T>;

export function listEmailApi(request: Request = api) {
  return {
    create: (input: ListEmailInput) => request<ListEmailDetail>('candidate/listEmails', 'POST', input),
    list: () => request<ListEmailView[]>('candidate/listEmails'),
    get: (id: string) => request<ListEmailDetail>(`candidate/listEmails/${encodeURIComponent(id)}`),
  };
}

/** A new idempotency key for one list email; a retry after an error sends the same one (D80-19). */
export const newRequestId = (): string => crypto.randomUUID();

/** What a list will send and whom it skipped, by reason: the listed reasons in their order, unknown ones last. */
export function summary(detail: ListEmailView & { recipients?: ListEmailRecipient[] }): ListEmailSummary {
  const counts = new Map<string, number>();
  for (const r of detail.recipients ?? []) {
    if (r.status !== 'skipped') continue;
    const reason = r.reason ?? '';
    counts.set(reason, (counts.get(reason) ?? 0) + 1);
  }
  const listed: string[] = [...SKIP_REASONS];
  const order = [...listed.filter(r => counts.has(r)), ...[...counts.keys()].filter(r => !listed.includes(r))];
  return {
    toSend: detail.pending + detail.queued + detail.sent,
    skipped: order.map(reason => ({ reason, count: counts.get(reason)! })),
    failed: detail.failed, unknown: detail.unknown,
  };
}

/** The catalog key of a person's state, or null for one this app doesn't know (shown as its code). */
export const statusKey = (status: string): string | null =>
  (RECIPIENT_STATUSES as readonly string[]).includes(status) ? `listEmail.status.${status}` : null;
/** The catalog key of a reason, or null for one this app doesn't know (shown as its code). */
export const reasonKey = (reason: string | null | undefined): string | null =>
  reason && (SKIP_REASONS as readonly string[]).includes(reason) ? `listEmail.reason.${reason}` : null;
/** The catalog key of a list's state, or null for an unknown one. */
export const listStatusKey = (status: string): string | null =>
  (LIST_STATUSES as readonly string[]).includes(status) ? `listEmail.listStatus.${status}` : null;
