import { onScopeDispose, reactive } from 'vue';
import { ApiError } from '../api.ts';
import { errorCode } from '../records/errors.ts';
import { bootstrap } from '../session.ts';
import { screenFlowsApi, type PausedRun } from './screen-flows-api.ts';
import { ScreenRunState } from './screen-run-state.ts';

class PausedFlowsState {
  rows: PausedRun[] = [];
  loading = false;
  error = '';
  userLocale = '';
  resuming = '';
  deleting = false;
  deleteError = '';
  resumeErrors: Record<string, string> = Object.create(null);
  private version = 0;
  private opening?: ScreenRunState;

  async load(refresh = false) {
    const current = ++this.version;
    this.loading = true;
    this.error = '';
    if (!refresh) this.rows = [];
    try {
      const [rows, user] = await Promise.all([screenFlowsApi.paused(), bootstrap()]);
      if (current !== this.version) return;
      this.rows = rows;
      this.userLocale = user?.locale?.replace('_', '-') ?? '';
    } catch (e) {
      if (current === this.version) { this.rows = []; this.error = errorCode(e); }
    } finally { if (current === this.version) this.loading = false; }
  }

  async resume(id: string, navigate: (path: string) => Promise<unknown>) {
    if (this.resuming || this.deleting || this.loading) return;
    this.resuming = id;
    delete this.resumeErrors[id];
    const run = new ScreenRunState();
    try {
      await run.resume(id);
      if (mountedList !== this) return;
      if (run.error) { this.resumeErrors[id] = run.error; return; }
      this.opening = run;
      if (await navigate('/flow-run/' + encodeURIComponent(id))) this.opening = undefined;
    } catch (e) {
      this.opening = undefined;
      this.resumeErrors[id] = errorCode(e);
    } finally { this.resuming = ''; }
  }

  // Only the window opened by this list consumes the screen just returned by Resume.
  takeOpening(id: string) {
    const state = this.opening;
    this.opening = undefined;
    return state?.run?.id === id ? state : undefined;
  }

  async remove(id: string) {
    if (this.deleting || this.resuming) return false;
    this.deleteError = '';
    this.deleting = true;
    try {
      await screenFlowsApi.discard(id);
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) {
        this.deleteError = errorCode(e);
        return false;
      }
    } finally { this.deleting = false; }
    return true;
  }
}

// The page stays mounted under its window. A direct visit to a run has no list.
let mountedList: PausedFlowsState | undefined;
export function usePausedFlows() {
  const state = reactive(new PausedFlowsState()) as PausedFlowsState;
  mountedList = state;
  onScopeDispose(() => { if (mountedList === state) mountedList = undefined; });
  return state;
}
export const currentPausedFlows = () => mountedList;
