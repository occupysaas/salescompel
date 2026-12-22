// State for Setup → Flows: the list and one flow's detail. Components stay thin; this holds the logic.
// Every message here is plain text: the components render it with {{ }}, never as HTML.
import { ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import { flowsApi, type Flow, type FlowDetail, type FlowReason, type FlowReport, type FlowsApi, type FlowVersion } from './flows-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;
/** How many versions the detail shows at first, and how many more each "Show more" adds. */
export const VERSION_PAGE = 20;

/** The message a failed request shows; a 403 names the permission flows need. */
export function flowFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.status === 403) return t('setup.flows.noAccess');
  return failure(e, t);
}

/** A flow's type: a process is named in words, any other type is its processType. */
export function flowType(processType: string, t: Translate): string {
  return processType === 'Workflow' || processType === 'InvocableProcess' ? t(`setup.flows.processType.${processType}`) : processType;
}

/** The reasons grouped by element, groups in the order their element first appears. */
export function groupReasons(reasons: FlowReason[]): { element: string; reasons: FlowReason[] }[] {
  const groups: { element: string; reasons: FlowReason[] }[] = [];
  for (const reason of reasons) {
    const group = groups.find(g => g.element === reason.element);
    if (group) group.reasons.push(reason);
    else groups.push({ element: reason.element, reasons: [reason] });
  }
  return groups;
}

export class FlowListState {
  flows: Flow[] = []; loading = false; error = '';
  private version = 0;
  private api: FlowsApi; private t: Translate;
  constructor(t: Translate, api: FlowsApi = flowsApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  /** refresh keeps the rows on screen while loading (after a modal closes); a failure still clears them. */
  async load(refresh = false): Promise<void> {
    const version = ++this.version;
    this.error = ''; this.loading = true;
    if (!refresh) this.flows = [];
    try {
      const flows = await this.api.list();
      if (version === this.version) this.flows = flows;
    } catch (e) {
      if (version === this.version) { this.flows = []; this.error = flowFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
}

export class FlowDetailState {
  apiName = ''; flow: FlowDetail | null = null;
  loading = false; loadError = '';
  shown = VERSION_PAGE;
  busy = false; actionError = '';
  /** The report of a refused activation, and the version it was for. */
  refusal: FlowReport | null = null; refusedVersion = 0;
  private version = 0;
  private api: FlowsApi; private t: Translate;
  constructor(t: Translate, api: FlowsApi = flowsApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  /** Every version, newest first. */
  get versions(): FlowVersion[] { return [...this.flow?.versions ?? []].sort((a, b) => b.number - a.number); }
  get visible(): FlowVersion[] { return this.versions.slice(0, this.shown); }
  get hasMore(): boolean { return this.versions.length > this.shown; }
  showMore(): void { this.shown += VERSION_PAGE; }

  async load(apiName = this.apiName): Promise<void> {
    const version = ++this.version;
    Object.assign(this, { apiName, flow: null, loadError: '', actionError: '', refusal: null, refusedVersion: 0, shown: VERSION_PAGE, loading: true });
    try {
      const flow = await this.api.get(apiName);
      if (version === this.version) this.flow = flow;
    } catch (e) {
      if (version === this.version) this.loadError = flowFailure(e, this.t);
    } finally { if (version === this.version) this.loading = false; }
  }
  /** Activates version n; true when it now runs. A refusal keeps the flow as it was and shows the report. */
  activate(n: number): Promise<boolean> { return this.run(() => this.api.activate(this.apiName, n), n); }
  deactivate(): Promise<boolean> { return this.run(() => this.api.deactivate(this.apiName), 0); }

  private async run(call: () => Promise<FlowDetail>, n: number): Promise<boolean> {
    if (this.busy || !this.flow) return false;
    const version = this.version;
    this.busy = true; this.actionError = ''; this.refusal = null; this.refusedVersion = 0;
    try {
      const flow = await call();
      if (version === this.version) this.flow = flow;
      return true;
    } catch (e) {
      if (version !== this.version) return false;
      if (e instanceof ApiError && e.status === 409 && e.flowReport) { this.refusal = e.flowReport; this.refusedVersion = n; }
      else this.actionError = flowFailure(e, this.t);
      return false;
    } finally { this.busy = false; }
  }
}
