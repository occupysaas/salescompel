import { api } from '../api.ts';
import { errorCode } from './errors.ts';
export interface BinEntry { id: string; object: string; name: string; deletedDate: string; deletedById: string }
interface BinPage { records: BinEntry[]; next: string | null }
interface BinResults { results: { id: string; success: boolean; errors: { statusCode: string; message: string }[] }[] }
// The codes undelete and empty answer per id; anything else shows the generic message.
const known = new Set(['UNDELETE_FAILED', 'INSUFFICIENT_ACCESS_OR_READONLY', 'DUPLICATE_VALUE', 'INVALID_ID_FIELD', 'SERVER_UNAVAILABLE']);
/** The catalog key for a per-id status code. The server's text is never shown. */
export function failureKey(code: string): string { return known.has(code) ? `recycleBin.error.${code}` : 'recycleBin.error.generic'; }
const path = 'candidate/recyclebin';
export class RecycleBinState {
  rows: BinEntry[] = [];
  selected: string[] = [];
  /** Per-row failure codes of the last action, by id. */
  failures: Record<string, string> = {};
  next = '';
  loading = false;
  busy = false;
  error = '';
  /** Counts of the last action. */
  outcome: { done: number; failed: number } | null = null;
  private version = 0;
  get hasMore(): boolean { return !!this.next; }
  cancel(): void { this.version++; }
  async load(): Promise<void> {
    this.version++;
    this.rows = []; this.selected = []; this.failures = {}; this.next = ''; this.outcome = null;
    await this.page('');
  }
  async more(): Promise<void> { if (this.next && !this.loading) await this.page(this.next); }
  private async page(after: string): Promise<void> {
    const version = ++this.version;
    this.loading = true; this.error = '';
    try {
      const data = await api<BinPage>(after ? `${path}?after=${encodeURIComponent(after)}` : path);
      if (version !== this.version) return;
      const have = new Set(this.rows.map(r => r.id));
      this.rows = [...this.rows, ...data.records.filter(r => !have.has(r.id))];
      this.next = data.next ?? '';
    } catch (e) {
      if (version !== this.version) return;
      // Never leave old rows next to an error.
      this.rows = []; this.selected = []; this.next = '';
      this.error = errorCode(e);
    } finally { if (version === this.version) this.loading = false; }
  }
  isSelected(id: string): boolean { return this.selected.includes(id); }
  toggle(id: string, on: boolean): void {
    this.selected = on ? (this.isSelected(id) ? this.selected : [...this.selected, id]) : this.selected.filter(s => s !== id);
  }
  /** Restores or permanently empties the selected rows; successes leave the list. */
  async run(action: 'undelete' | 'empty'): Promise<boolean> {
    const ids = this.rows.map(r => r.id).filter(id => this.isSelected(id)).slice(0, 200);
    if (!ids.length || this.busy) return false;
    const version = this.version;
    this.busy = true; this.error = ''; this.failures = {}; this.outcome = null;
    try {
      const { results } = await api<BinResults>(`${path}/${action}`, 'POST', { ids });
      if (version !== this.version) return false;
      const done = new Set<string>(), failures: Record<string, string> = {};
      // Results come back in request order; their ids are the 18-character forms.
      results.forEach((r, i) => { if (r.success) done.add(ids[i]); else failures[ids[i]] = r.errors[0]?.statusCode ?? ''; });
      this.rows = this.rows.filter(r => !done.has(r.id));
      this.selected = this.selected.filter(id => !done.has(id));
      this.failures = failures;
      this.outcome = { done: done.size, failed: results.length - done.size };
      return true;
    } catch (e) {
      if (version === this.version) this.error = errorCode(e);
      return false;
    } finally { this.busy = false; }
  }
}
