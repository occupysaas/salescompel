// Client for Setup → Outbound messages (Plan 98): candidate/outboundMessages and candidate/outboundDeliveries. Every
// call needs Modify All Data. The types mirror the server's JSON (internal/platform/http_outbound_messages.go and
// http_outbound_deliveries.go). An endpoint can hold a token: it belongs on the page and nowhere else.
import { api, apiBlob } from '../api.ts';
import type { Request } from './flows-api.ts';

/** One row of the list. label, endpoint and user are '' when the stored definition can't be read. */
export interface OutboundMessage {
  id: string; object: string; name: string; label: string; endpoint: string; user: string;
  /** The switch. */
  sending: boolean;
  /** Whether the message can be sent, whatever the switch says. */
  runs: boolean;
  waiting: number; failed: number;
}
export interface OutboundProblem { code: string; message: string }
export interface OutboundRule { id: string; name: string; active: boolean }
export interface OutboundFlow { name: string; version: number; active: boolean; waiting: boolean }
export interface OutboundMessageDetail extends OutboundMessage {
  description: string; apiVersion: string;
  /** As stored: Id is always sent and may be missing here. */
  fields: string[];
  includeSessionId: boolean; useDeadLetterQueue: boolean; protected: boolean;
  problems: OutboundProblem[]; rules: OutboundRule[]; flows: OutboundFlow[];
}

export type DeliveryView = 'waiting' | 'failed';
export interface OutboundDelivery {
  id: string; messageId: string; object: string; message: string; recordId: string;
  state: 'pending' | 'sending' | 'failed'; attempts: number;
  dueAt: string; expiresAt: string; createdAt: string; updatedAt: string;
  /** One of ERROR_CODES (outbound-messages.ts), or ''. */
  lastError: string;
  /** 0 when no answer came. */
  lastStatus: number;
}
/** One page; next is the cursor of the page after it, '' on the last one. */
export interface OutboundDeliveryPage { items: OutboundDelivery[]; next: string }

const messages = 'candidate/outboundMessages', deliveries = 'candidate/outboundDeliveries';
const enc = encodeURIComponent;

export const outboundMessagesApi = (request: Request = api, blob: (path: string) => Promise<Blob> = apiBlob) => ({
  list: async () => ((await request(messages)) as { items: OutboundMessage[] }).items,
  get: (id: string) => request(`${messages}/${enc(id)}`) as Promise<OutboundMessageDetail>,
  /** Turns a message on or off and answers its detail. */
  setSending: (id: string, sending: boolean) => request(`${messages}/${enc(id)}`, 'PATCH', { sending }) as Promise<OutboundMessageDetail>,
  wsdl: (id: string) => blob(`${messages}/${enc(id)}/wsdl`),
  /** The page after the cursor before, or the first one. */
  deliveries: (state: DeliveryView, before = '') =>
    request(`${deliveries}?${new URLSearchParams({ state, ...(before ? { before } : {}) })}`) as Promise<OutboundDeliveryPage>,
  /** Makes a delivery due now. */
  retry: (id: string) => request(`${deliveries}/${enc(id)}/retry`, 'POST') as Promise<OutboundDelivery>,
  remove: async (id: string) => { await request(`${deliveries}/${enc(id)}`, 'DELETE'); },
});
export type OutboundMessagesApi = ReturnType<typeof outboundMessagesApi>;
