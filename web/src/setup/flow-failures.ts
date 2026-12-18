// State for Setup → Failed flow interviews: the run log, its flow filter and who gets the error emails.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { reactive } from 'vue';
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
  /** Whether a load has finished, so an entry that isn't in items doesn't exist here. */
  loaded = false;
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

  /** The first page. refresh keeps the rows on screen meanwhile and reloads as many as they are. */
  async load(flow = this.flow, refresh = false): Promise<void> {
    const shown = refresh ? this.items.length : 0;
    this.flow = flow;
    if (!refresh) { this.items = []; this.hasMore = false; this.loaded = false; }
    await this.fetch([], shown);
  }
  /** The page after the last entry still shown. */
  async more(): Promise<void> {
    if (this.hasMore && !this.loading) await this.fetch(this.items, 0);
  }
  private async fetch(items: FlowFailure[], atLeast: number): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    try {
      let more: boolean;
      do {
        const page = await this.api.list(this.flow, items.at(-1)?.id);
        if (version !== this.version) return;
        // A row deleted meanwhile must neither return nor be the one the next page follows.
        items = [...items, ...page.items].filter(i => !this.removed.has(i.id));
        more = page.more && page.items.length > 0;
      } while (more && items.length < atLeast);
      this.items = items;
      this.hasMore = more; this.loaded = true;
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
