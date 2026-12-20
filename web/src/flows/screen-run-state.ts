import { ApiError } from '../api.ts';
import { errorCode } from '../records/errors.ts';
import { serializeBody } from '../records/fields.ts';
import { screenFlowsApi as client, type Answer, type Answers, type FieldError, type FieldView, type ScreenRun, type Step } from './screen-flows-api.ts';
import { visibleFields } from './screen-visibility.ts';

export function newRequestId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('');
}

function blank(value: Answer | undefined) {
  return value == null || typeof value === 'string' && !value.trim() || Array.isArray(value) && !value.length;
}
export function blurCode(f: FieldView, value: Answer | undefined): string {
  if (blank(value)) return f.required ? 'REQUIRED' : '';
  if (typeof value !== 'string') return '';
  if (f.type === 'email' && ([...value].length > 80 || !/^[^@\s\p{Cc}]+@[^@\s.\p{Cc}]+(?:\.[^@\s.\p{Cc}]+)+$/u.test(value))) return 'BAD_EMAIL';
  if (f.type === 'url') {
    try { if (/^https?:\/\//i.test(value) && new URL(value).hostname) return ''; } catch { /* incomplete URL */ }
    return 'BAD_URL';
  }
  return '';
}

type Operation = () => Promise<void>;

export class ScreenRunState {
  run: ScreenRun | null = null;
  answers: Answers = Object.create(null);
  errors: Record<string, FieldError> = Object.create(null);
  busy = false;
  error = '';
  private initial = '';
  private pending: Operation | null = null;
  private started?: (run: ScreenRun) => Promise<unknown>;
  constructor(started?: (run: ScreenRun) => Promise<unknown>) { this.started = started; }

  get resumed() { return this.run?.resumed ?? false; }
  get closePrompt(): 'discard' | 'changed' | 'resumed' | null {
    if (this.run?.status !== 'running') return null;
    if (this.resumed) return serializeBody(this.submission()) !== this.initial ? 'resumed' : null;
    return this.run.changed ? 'changed' : 'discard';
  }
  get canRetry() { return !!this.pending; }
  get visible() {
    if (!this.run?.screen) return new Set<string>();
    const draft = Object.fromEntries(Object.entries(this.answers).map(([k, v]) => [k, blank(v) ? null : v]));
    return visibleFields(this.run.screen, draft);
  }
  private submission(): Answers {
    const visible = this.visible;
    return Object.fromEntries((this.run?.screen?.fields ?? [])
      .filter(f => f.type !== 'displayText' && visible.has(f.name))
      .map(f => [f.name, blank(this.answers[f.name]) ? null : this.answers[f.name]]));
  }
  private accept(run: ScreenRun) {
    this.run = run;
    this.answers = Object.assign(Object.create(null), Object.fromEntries((run.screen?.fields ?? [])
      .filter(f => f.type !== 'displayText').map(f => [f.name, f.value ?? null])));
    this.initial = serializeBody(this.submission());
  }
  private async send(action: Operation, operation?: Step | 'open' | 'discard') {
    if (this.busy) return;
    this.busy = true;
    this.pending = null;
    this.errors = Object.create(null);
    this.error = '';
    try { await action(); }
    catch (e) {
      if (e instanceof ApiError && e.screenRun) {
        this.accept(e.screenRun);
        this.error = 'STALE_REVISION';
      } else if (e instanceof ApiError && e.screenFields) {
        for (const issue of e.screenFields) this.errors[issue.field] = issue;
        this.error = 'INVALID_ANSWERS';
      } else if (e instanceof ApiError && e.status === 404 && operation) {
        this.run = null;
        this.error = 'RUN_GONE';
      } else {
        this.error = errorCode(e);
        if (!(e instanceof ApiError) || e.status >= 500 || e.status === 429) this.pending = () => this.send(action, operation);
      }
    } finally { this.busy = false; }
  }
  async retry() { await this.pending?.(); }
  async start(name: string, query: Record<string, unknown>, requestId = newRequestId()) {
    if (this.busy) return;
    await this.send(async () => {
      this.accept(await client.start(name, requestId, query));
      await this.started?.(this.run!);
    });
  }
  async open(id: string) {
    await this.send(async () => this.accept(await client.open(id)), 'open');
  }
  private async step(action: Step, reason?: string) {
    if (!this.run || this.busy) return;
    const { id, revision } = this.run;
    const body = action === 'resume' ? { revision } : { revision, answers: this.submission(), reason };
    await this.send(async () => {
      const current = await client.step(id, action, body);
      this.accept(current);
    }, action);
  }
  next() { return this.step('next'); }
  previous() { return this.step('previous'); }
  pause(reason: string) { return this.step('pause', reason); }
  async resume(id: string) {
    if (this.busy) return;
    if (this.run?.id !== id) {
      await this.open(id);
      if (this.canRetry) {
        this.pending = () => this.resume(id);
        return;
      }
    }
    if (this.run?.id === id && this.run.status === 'paused') await this.step('resume');
  }
  async discard() {
    if (this.run?.status !== 'running' || this.resumed || this.busy) return;
    const { id } = this.run;
    await this.send(async () => { await client.discard(id); this.run = null; }, 'discard');
  }
}
