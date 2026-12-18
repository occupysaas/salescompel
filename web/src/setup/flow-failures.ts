// State for Setup → Failed flow interviews: the run log, its flow filter and who gets the error emails.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { reactive } from 'vue';
import { ApiError } from '../api.ts';
import { flowFailure } from './flow-state.ts';
import { flowsApi, type FlowsApi } from './flows-api.ts';
import { flowFailuresApi, type FlowFailure, type FlowFailuresApi } from './flow-failures-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;

export const sourceKey = (source: FlowFailure['source']): string => `setup.flowFailures.source.${source}`;
export const emailStatusKey = (status: FlowFailure['emailStatus']): string => `setup.flowFailures.emailStatus.${status || 'none'}`;
/** The addresses typed one per line. */
export const parseRecipients = (text: string): string[] => text.split('\n').map(line => line.trim()).filter(Boolean);
export function failureTime(value: string, locale: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}

export class FlowFailuresState {
  flow = ''; items: FlowFailure[] = []; hasMore = false;
  loading = false; error = ''; deleting = false; deleteError = '';
  flows: string[] = []; flowsLoading = false; flowsError = '';
  /** Who gets the error emails: [] is the user who last modified the flow, null is not loaded. */
  recipients: string[] | null = null;
  recipientsLoading = false; recipientsError = ''; saving = false; saveError = '';
  private version = 0;
  private removed = new Set<string>();
  private t: Translate; private api: FlowFailuresApi; private flowList: Pick<FlowsApi, 'list'>;
  constructor(t: Translate, api: FlowFailuresApi = flowFailuresApi(), flowList: Pick<FlowsApi, 'list'> = flowsApi()) { this.t = t; this.api = api; this.flowList = flowList; }
  cancel(): void { this.version++; }

  /** The first page. refresh keeps the rows on screen meanwhile and reloads until the last of them, or the log's end. */
  async load(flow = this.flow, refresh = false): Promise<void> {
    const last = refresh ? this.items.at(-1) : undefined;
    this.flow = flow;
    if (!refresh) { this.items = []; this.hasMore = false; }
    await this.fetch([], last);
  }
  /** The page after the last entry still shown. */
  async more(): Promise<void> {
    if (this.hasMore && !this.loading) await this.fetch(this.items);
  }
  private async fetch(items: FlowFailure[], until?: FlowFailure): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    try {
      let more: boolean, reached = !until;
      do {
        const page = await this.api.list(this.flow, items.at(-1)?.id);
        if (version !== this.version) return;
        // A row deleted meanwhile must neither return nor be the one the next page follows.
        items = [...items, ...page.items].filter(i => !this.removed.has(i.id));
        // An older entry means that the row is gone: another admin deleted it.
        reached ||= page.items.some(i => i.id === until!.id || Date.parse(i.failedAt) < Date.parse(until!.failedAt));
        more = page.more && page.items.length > 0;
      } while (more && !reached);
      this.items = items;
      this.hasMore = more;
    } catch (e) {
      // Never leave old rows next to an error.
      if (version === this.version) { this.items = []; this.hasMore = false; this.error = flowFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  /** Deletes one entry; true when it is gone. A failure keeps the row and sets deleteError. */
  async remove(id: string): Promise<boolean> {
    if (this.deleting) return false;
    this.deleting = true; this.deleteError = '';
    try {
      await this.api.remove(id);
      this.removed.add(id);
      this.items = this.items.filter(i => i.id !== id);
      if (!this.items.length) void this.more();
      return true;
    } catch (e) { this.deleteError = flowFailure(e, this.t); return false; }
    finally { this.deleting = false; }
  }

  async loadFlows(): Promise<void> {
    this.flowsLoading = true; this.flowsError = '';
    try { this.flows = (await this.flowList.list()).map(f => f.apiName); }
    catch (e) { this.flows = []; this.flowsError = flowFailure(e, this.t); }
    finally { this.flowsLoading = false; }
  }
  /** The filter's value: the listed flow it names (names match without regard to case), else as given. */
  get selectedFlow(): string { return this.flows.find(f => f.toLowerCase() === this.flow.toLowerCase()) ?? this.flow; }
  get flowOptions(): string[] { return !this.flow || this.flows.includes(this.selectedFlow) ? this.flows : [...this.flows, this.flow]; }

  async loadRecipients(): Promise<void> {
    this.recipientsLoading = true; this.recipientsError = '';
    try { this.recipients = await this.api.recipients(); }
    catch (e) { this.recipients = null; this.recipientsError = flowFailure(e, this.t); }
    finally { this.recipientsLoading = false; }
  }
  /** Replaces the recipients; true when stored. A refusal keeps the old ones and sets saveError. */
  async saveRecipients(list: string[]): Promise<boolean> {
    if (this.saving) return false;
    this.saving = true; this.saveError = '';
    try { this.recipients = await this.api.setRecipients(list); return true; }
    catch (e) { this.saveError = flowFailure(e, this.t); return false; }
    finally { this.saving = false; }
  }
}

/** The entry a detail shows: the one the list holds, else fetched by its id. */
export class FlowFailureState {
  entry: FlowFailure | null = null; loading = false; error = ''; notFound = false;
  private version = 0;
  private t: Translate; private api: Pick<FlowFailuresApi, 'get'>;
  constructor(t: Translate, api: Pick<FlowFailuresApi, 'get'> = flowFailuresApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  async load(id: string, held?: FlowFailure): Promise<void> {
    const version = ++this.version;
    Object.assign(this, { entry: held ?? null, loading: !held, error: '', notFound: false });
    if (held) return;
    try {
      const entry = await this.api.get(id);
      if (version === this.version) this.entry = entry;
    } catch (e) {
      if (version !== this.version) return;
      if (e instanceof ApiError && e.status === 404) this.notFound = true;
      else this.error = flowFailure(e, this.t);
    } finally { if (version === this.version) this.loading = false; }
  }
}

// The list page and the detail modal over it show the same entries, so they share one state while either is open.
let shared: FlowFailuresState | null = null, users = 0;
export function acquireFlowFailures(t: Translate): FlowFailuresState {
  users++;
  return shared ??= reactive(new FlowFailuresState(t)) as FlowFailuresState;
}
export function releaseFlowFailures(): void {
  if (--users > 0) return;
  shared?.cancel();
  shared = null;
}
