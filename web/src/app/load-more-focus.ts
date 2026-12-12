import { nextTick } from 'vue';

const control = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled])';

/**
 * Runs a "Load more" and keeps the keyboard user's place (docs/ui-ux.md, "Loading").
 * The spinner takes the button's place, which removes the focused button. Once the page
 * settles, focus goes to the first newly loaded item (its first link or control, else the
 * item itself), else back to the button, else to the error's Retry, else to the page heading.
 * Focus the user has moved elsewhere in the meantime is left alone.
 */
export async function loadMore(root: HTMLElement | null | undefined, selectors: { items: string; button: string }, run: () => Promise<unknown>): Promise<void> {
  const before = root?.querySelectorAll(selectors.items).length ?? 0;
  try { await run(); } finally {
    await nextTick();
    const active = document.activeElement;
    if (root && (!active || active === document.body)) {
      const item = root.querySelectorAll<HTMLElement>(selectors.items)[before];
      let target = item?.querySelector<HTMLElement>(control) ?? null;
      if (item && !target) { item.tabIndex = -1; target = item; }
      target ??= root.querySelector<HTMLElement>(`${selectors.button}:not([disabled])`)
        ?? root.querySelector<HTMLElement>('[role="alert"] button')
        ?? root.querySelector<HTMLElement>('h1[tabindex]');
      target?.focus();
    }
  }
}
