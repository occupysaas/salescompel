// Updates the document title and focus once a page or modal has loaded, unless its component
// unmounted meanwhile (a modal closed before its record loaded): focusing the page heading then
// would take focus and scroll position away from the page underneath.
import { nextTick, onScopeDispose } from 'vue';
import { updatePage } from './route-guard.ts';
export function usePageUpdate(update: () => void = () => updatePage()): () => Promise<boolean> {
  let active = true;
  onScopeDispose(() => { active = false; });
  return async () => {
    await nextTick();
    if (!active) return false;
    update();
    return true;
  };
}
