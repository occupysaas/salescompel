// Leave guard for a route modal with unsaved changes: asks through the modal's
// confirmation on route changes and reloads, and lets Cancel/Discard leave without asking again.
import { onBeforeUnmount } from 'vue';
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router';

export interface LeaveGuardOptions {
  /** Asks the modal to close; resolves true when the person confirmed (or nothing is unsaved). */
  requestClose: () => Promise<boolean>;
  dirty: () => boolean;
  /** Navigates away (the route modal's close). */
  close: () => Promise<void>;
  /** True when the guard must not ask (for example the session ended). */
  skip?: () => boolean;
}

export function useModalLeaveGuard(options: LeaveGuardOptions) {
  // Set while the person's choice to leave is being navigated, so the guard doesn't ask again.
  let discarding = false;
  // True while a route guard asks; the modal's close event then must not start a second navigation.
  let guarding = false;
  const unsaved = () => !options.skip?.() && options.dirty();
  async function canLeave(): Promise<boolean> {
    if (discarding || !unsaved()) return true;
    guarding = true;
    try { return await options.requestClose(); }
    finally { guarding = false; }
  }
  onBeforeRouteLeave(canLeave);
  onBeforeRouteUpdate(canLeave);
  function beforeUnload(event: BeforeUnloadEvent) {
    if (unsaved()) { event.preventDefault(); event.returnValue = ''; }
  }
  const hasWindow = typeof window !== 'undefined';
  if (hasWindow) window.addEventListener('beforeunload', beforeUnload);
  onBeforeUnmount(() => { if (hasWindow) window.removeEventListener('beforeunload', beforeUnload); });
  /** Leaves without asking. The flag lasts only for the close navigation, which may be refused or leave the form mounted. */
  async function discard(): Promise<void> {
    discarding = true;
    try { await options.close(); }
    finally { discarding = false; }
  }
  /** The modal's @close handler. */
  function closed(): void {
    if (guarding) return;
    void discard();
  }
  return { discard, closed, canLeave };
}
