// Route-modal host: tracks the page (and optional detail modal) under the
// topmost modal route, keeps it in history state and closes to the layer below.
import { computed, getCurrentInstance, nextTick, onBeforeUnmount, readonly, shallowRef, type ComputedRef, type Ref } from 'vue';
import { START_LOCATION, type RouteLocationNormalized, type RouteLocationNormalizedLoaded, type Router } from 'vue-router';
import { describe as liveDescribe } from '../records/metadata.ts';
import { closeTarget, fallbackLayers, isModal, keepsNavigationFocus, nextLayers, parentReference, readSavedLayers, shouldNotifyClosed, type Layers, type RouteLike } from './modal-layers.ts';
declare module 'vue-router' {
  interface RouteMeta {
    modal?: 'standard' | 'full';
    kind?: 'detail' | 'form';
  }
}
type Describe = (o: string) => Promise<{ fields: { name: string; referenceTo?: string[] }[] }>;
type HistoryLike = Pick<History, 'state' | 'replaceState'>;
const current = shallowRef<Router | null>(null);
let browserHistory: HistoryLike | null = null;
const layerState = shallowRef<Layers | null>(null);
// Layers before the latest navigation; scrollBehavior runs after afterEach.
let previousLayers: Layers | null = null;
const closedCallbacks = new Set<() => void>();
// One-shot: the next navigation (a close to the page) moves focus to the page heading.
let focusPageNext = false;
let focusPage = false;
export const layers: Readonly<Ref<Layers | null>> = readonly(layerState);
const like = (r: RouteLocationNormalized): RouteLike => r as unknown as RouteLike;
const resolve = (router: Router, path: string) => router.resolve(path) as unknown as RouteLocationNormalizedLoaded;
export const pageRoute: ComputedRef<RouteLocationNormalizedLoaded> = computed(() => {
  const router = current.value!;
  return layerState.value ? resolve(router, layerState.value.page) : router.currentRoute.value;
});
export const detailRoute: ComputedRef<RouteLocationNormalizedLoaded | null> = computed(() =>
  layerState.value?.detail && current.value ? resolve(current.value, layerState.value.detail) : null);
async function parentObject(to: RouteLike, describe: Describe): Promise<string | undefined> {
  const parent = parentReference(to);
  if (!parent || typeof to.params.object !== 'string') return undefined;
  try {
    const field = (await describe(to.params.object)).fields.find(f => f.name === parent.field);
    const object = to.query.parentObject;
    if (typeof object === 'string' && field?.referenceTo?.includes(object)) return object;
    return field?.referenceTo?.length === 1 ? field.referenceTo[0] : undefined;
  } catch { return undefined; }
}
export function installRouteModals(router: Router, deps: { describe?: Describe; history?: HistoryLike } = {}): void {
  const describe = deps.describe ?? liveDescribe;
  const history = deps.history ?? window.history;
  current.value = router;
  browserHistory = history;
  layerState.value = null;
  previousLayers = null;
  let pending: Layers | null = null;
  router.beforeResolve(async (to, from) => {
    const target = like(to);
    if (!isModal(target)) { pending = null; return; }
    const state = history.state as { current?: unknown } | null;
    const saved = readSavedLayers(state);
    // First load (reload, deep link) or back/forward onto an entry that saved its layers.
    if (from === START_LOCATION || (saved && state?.current === to.fullPath)) {
      pending = saved ?? fallbackLayers(target, await parentObject(target, describe));
      return;
    }
    pending = nextLayers(target, like(from), layerState.value);
  });
  router.afterEach(async (to, from, failure) => {
    focusPage = !failure && focusPageNext;
    focusPageNext = false;
    if (failure) return;
    previousLayers = layerState.value;
    layerState.value = pending;
    history.replaceState({ ...(history.state as object | null), scLayers: pending }, '');
    if (!shouldNotifyClosed(like(to), like(from))) return;
    // Let closing modals unmount first so only the layers that stay refresh.
    await nextTick();
    for (const callback of [...closedCallbacks]) callback();
  });
}
// Opening a modal, or closing to the page that was underneath it, keeps the page's scroll position.
export function keepsScroll(to: RouteLocationNormalized, from: RouteLocationNormalized): boolean {
  if (isModal(like(to))) return true;
  if (!isModal(like(from)) || !previousLayers || !current.value) return false;
  return to.path === current.value.resolve(previousLayers.page).path;
}
// Whether the latest navigation leaves focus where the closing modal returned it, instead of
// moving it to the page heading. Read synchronously in a later afterEach hook.
export function keepsFocus(to: RouteLocationNormalized, from: RouteLocationNormalized): boolean {
  return !focusPage && keepsNavigationFocus(like(to), like(from));
}
/** Closes to target: back when it is the previous entry, else in place of the current one. */
export async function go(target: string): Promise<void> {
  const router = current.value!;
  if ((browserHistory?.state as { back?: unknown } | null)?.back !== target) {
    await router.replace(target);
    return;
  }
  await new Promise<void>(done => {
    const stop = router.afterEach(() => { stop(); done(); });
    router.back();
  });
}
// focusPage: the element that opened the modal may be gone (a deleted record's row), so focus the page heading.
export function useRouteModal(): { close(): Promise<void>; closeToPage(options?: { focusPage?: boolean }): Promise<void>; overDetail: ComputedRef<boolean> } {
  const top = () => like(current.value!.currentRoute.value);
  return {
    async close() {
      if (layerState.value) await go(closeTarget(top(), layerState.value));
    },
    async closeToPage(options = {}) {
      if (!layerState.value) return;
      focusPageNext = !!options.focusPage;
      try { await go(layerState.value.page); } finally { focusPageNext = false; }
    },
    overDetail: computed(() => !!current.value && top().meta.kind === 'form' && !!layerState.value?.detail),
  };
}
export function onModalClosed(callback: () => void): void {
  closedCallbacks.add(callback);
  if (getCurrentInstance()) onBeforeUnmount(() => { closedCallbacks.delete(callback); });
}
