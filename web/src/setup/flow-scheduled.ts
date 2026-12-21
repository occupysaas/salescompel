// State for the "Scheduled work" section of a flow's detail: the pending, running and failed items the scheduler holds.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { flowFailure } from './flow-state.ts';
import { flowsApi, type FlowsApi, type ScheduledItem } from './flows-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;

export interface ScheduledRow {
  id: string; kind: string; target: string; record: string; due: string; state: string; attempts: number; error: string;
  /** A running item belongs to the scheduler, and a schedule row is the flow's schedule: neither can be deleted. */
  canDelete: boolean;
}

/** The table rows: kind and state in words, the due time through format, or what an item without one waits for. */
export function scheduledRows(items: ScheduledItem[], t: Translate, format: (dueAt: string) => string): ScheduledRow[] {
  return items.map(i => ({ id: i.id, kind: t(`setup.flows.scheduledKind.${i.kind}`), target: i.path, record: i.recordId, due: i.dueAt === null ? t('setup.flows.scheduledNoDate') : format(i.dueAt),
    state: t(`setup.flows.scheduledState.${i.state}`), attempts: i.attempts, error: i.error, canDelete: i.state !== 'running' && i.kind !== 'schedule' }));
}

export class FlowScheduledState {
  apiName = ''; items: ScheduledItem[] = [];
  loading = false; error = ''; deleting = false; deleteError = '';
  private version = 0;
  private api: Pick<FlowsApi, 'listScheduled' | 'removeScheduled'>; private t: Translate;
  constructor(t: Translate, api: Pick<FlowsApi, 'listScheduled' | 'removeScheduled'> = flowsApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  async load(apiName = this.apiName): Promise<void> {
    const version = ++this.version;
    Object.assign(this, { apiName, items: [], error: '', loading: true });
    try {
      const items = await this.api.listScheduled(apiName);
      if (version === this.version) this.items = items;
    } catch (e) {
      if (version === this.version) this.error = flowFailure(e, this.t);
    } finally { if (version === this.version) this.loading = false; }
  }
  /** Deletes one item; true when it is gone. A failure keeps the row and sets deleteError. */
  async remove(id: string): Promise<boolean> {
    if (this.deleting) return false;
    this.deleting = true; this.deleteError = '';
    try {
      await this.api.removeScheduled(this.apiName, id);
      this.items = this.items.filter(i => i.id !== id);
      return true;
    } catch (e) { this.deleteError = flowFailure(e, this.t); return false; }
    finally { this.deleting = false; }
  }
}
