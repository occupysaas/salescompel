// State and wording for Setup → Outbound messages: the messages, the waiting and the failed deliveries, and what the
// page, the detail and the switch share. Every text here is plain: the components render it with {{ }}, never as HTML.
import { ApiError } from '../api.ts';
import { sessionDateFormat } from '../session.ts';
import { failure } from './rule-state.ts';
import {
  outboundMessagesApi, type DeliveryView, type OutboundDelivery, type OutboundMessage, type OutboundMessageDetail, type OutboundMessagesApi,
} from './outbound-messages-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;

/** Why the last attempt of a delivery failed. The server sends no other code. */
export const ERROR_CODES = ['address', 'timeout', 'transport', 'size', 'status', 'ack', 'user', 'message', 'interrupted'] as const;

const status = (e: unknown): number => e instanceof ApiError ? e.status : 0;
/** The message a failed request shows; a 403 names the permission the page needs. */
export const outboundFailure = (e: unknown, t: Translate): string => status(e) === 403 ? t('setup.outbound.noAccess') : failure(e, t);
/** Another admin or the server got to the delivery first: it is being sent, or it is gone. */
const outdated = (e: unknown): boolean => status(e) === 409 || status(e) === 404;
export function deliveryFailure(e: unknown, t: Translate): string {
  return outdated(e) ? t(status(e) === 409 ? 'setup.outbound.beingSent' : 'setup.outbound.deliveryGone') : outboundFailure(e, t);
}
/** Another admin or a deploy deleted the message. */
export const messageGone = (e: unknown): boolean => status(e) === 404;
export const messageFailure = (e: unknown, t: Translate): string => messageGone(e) ? t('setup.outbound.messageGone') : outboundFailure(e, t);
export const wsdlFailure = (e: unknown, t: Translate): string => status(e) === 409 ? t('setup.outbound.noWsdl') : messageFailure(e, t);

/** The error of a delivery in words. A waiting one without an error has none to show. */
export function errorText(d: Pick<OutboundDelivery, 'state' | 'lastError'>, t: Translate): string {
  if (!d.lastError) return d.state === 'failed' ? t('setup.outbound.error.none') : '';
  return (ERROR_CODES as readonly string[]).includes(d.lastError)
    ? t(`setup.outbound.error.${d.lastError}`) : t('setup.outbound.error.unknown', { code: d.lastError });
}
/** How many deliveries wait, and what turning the message on does with them. */
export function waitingText(count: number, t: Translate, locale?: string): string {
  const form = new Intl.PluralRules(locale).select(count);
  return t(`setup.outbound.waitingOn.${form === 'one' || form === 'two' ? form : 'other'}`, { count });
}
export function outboundTime(value: string, locale?: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : sessionDateFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}
/** What a message sends: Id always, then the other fields as stored. */
export const sentFields = (fields: string[]): string[] => ['Id', ...fields.filter(f => f.toLowerCase() !== 'id')];
/** A name is unique within its object only. */
export const messageName = (m: { object: string; name: string }): string => `${m.object}.${m.name}`;
/** The name the server gives the file. */
export const wsdlFile = (name: string): string => `${/^[A-Za-z0-9_]+$/.test(name) ? name : 'outbound_message'}.wsdl`;
/** Isolated from the sentence around it (U+2068, U+2069), so right-to-left languages read in order. */
export const isolate = (value: string): string => `\u2068${value}\u2069`;

/**
 * What a click on a switch asks for: 'on', 'off' or nothing. The box goes back to the stored state at once and moves
 * only when the server has changed it, so a cancelled or refused change needs no redraw and the box keeps the focus.
 */
export function switchChoice(event: Event, stored: boolean): 'on' | 'off' | '' {
  const box = event.target as HTMLInputElement, wanted = box.checked;
  box.checked = stored;
  return wanted === stored ? '' : wanted ? 'on' : 'off';
}

/** The messages, in the order the server answers. deleted runs when one turned out to be gone, with its deliveries. */
export class OutboundListState {
  rows: OutboundMessage[] = []; loading = false; error = ''; busy = false; actionError = '';
  private version = 0;
  private t: Translate; private api: OutboundMessagesApi; private deleted: () => void;
  constructor(t: Translate, api: OutboundMessagesApi = outboundMessagesApi(), deleted: () => void = () => {}) { this.t = t; this.api = api; this.deleted = deleted; }
  cancel(): void { this.version++; }
  /** refresh keeps the rows on screen while loading; a failure still removes them. */
  async load(refresh = false): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    if (!refresh) this.rows = [];
    try {
      const rows = await this.api.list();
      if (version === this.version) this.rows = rows;
    } catch (e) {
      if (version === this.version) { this.rows = []; this.error = outboundFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  /** Shows what a switch answered. A list that was on its way may be older than that. */
  changed(detail: OutboundMessageDetail): void {
    this.rows = this.rows.map(r => r.id === detail.id ? detail : r);
    if (this.loading) void this.load(true);
  }
  /** A message no longer exists: it leaves the list, and its deliveries theirs. */
  gone(): void {
    void this.load(true);
    this.deleted();
  }
  /** A refusal shows in actionError; one that says the message is gone reloads as well. */
  async turnOff(id: string): Promise<void> {
    if (this.busy) return;
    this.busy = true; this.actionError = '';
    try { this.changed(await this.api.setSending(id, false)); }
    catch (e) { this.actionError = messageFailure(e, this.t); if (messageGone(e)) this.gone(); }
    finally { this.busy = false; }
  }
}

/** The waiting or the failed deliveries. changed runs when the counts of the messages may have changed. */
export class OutboundDeliveriesState {
  view: DeliveryView = 'waiting'; items: OutboundDelivery[] = [];
  /** The cursor of the page after the rows, '' when there is none. */
  next = '';
  loading = false; error = ''; busy = false; actionError = ''; deleteError = '';
  private version = 0;
  private t: Translate; private api: OutboundMessagesApi; private changed: () => void;
  constructor(t: Translate, api: OutboundMessagesApi = outboundMessagesApi(), changed: () => void = () => {}) { this.t = t; this.api = api; this.changed = changed; }
  cancel(): void { this.version++; }

  /** The first page. refresh keeps the rows on screen meanwhile and reloads at least as many, or all there are. */
  async load(view: DeliveryView = this.view, refresh = false): Promise<void> {
    const least = refresh ? this.items.length : 0;
    this.view = view;
    if (!refresh) { this.items = []; this.next = ''; this.actionError = ''; }
    await this.fetch([], '', least);
  }
  async more(): Promise<void> {
    if (this.next && !this.loading) await this.fetch(this.items, this.next, 0);
  }
  private async fetch(items: OutboundDelivery[], next: string, least: number): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    try {
      do {
        const page = await this.api.deliveries(this.view, next);
        if (version !== this.version) return;
        items = [...items, ...page.items];
        next = page.next;
      } while (next && items.length < least);
      this.items = items; this.next = next;
    } catch (e) {
      // Never leave old rows next to an error.
      if (version === this.version) { this.items = []; this.next = ''; this.error = outboundFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  private async reload(): Promise<void> {
    this.changed();
    await this.load(this.view, true);
  }

  /** Makes a delivery due now. A refusal shows in actionError; one that says the row is out of date reloads as well. */
  async retry(id: string): Promise<void> {
    if (this.busy) return;
    this.busy = true; this.actionError = '';
    let reload = true;
    try { await this.api.retry(id); }
    catch (e) { this.actionError = deliveryFailure(e, this.t); reload = outdated(e); }
    finally { this.busy = false; }
    if (reload) await this.reload();
  }
  /** Deletes a delivery; true when it is gone. A refusal shows in deleteError. */
  async remove(id: string): Promise<boolean> {
    if (this.busy) return false;
    this.busy = true; this.deleteError = '';
    try {
      await this.api.remove(id);
      this.items = this.items.filter(d => d.id !== id);
      void this.reload();
      return true;
    } catch (e) {
      this.deleteError = deliveryFailure(e, this.t);
      if (outdated(e)) void this.reload();
      return false;
    } finally { this.busy = false; }
  }
}
