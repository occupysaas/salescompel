import { shallowRef } from 'vue';
import type { ObjectSummary } from '../api';
import { sobjects } from '../records/metadata.ts';
import { onSessionEnded } from '../session.ts';
export const objects = shallowRef<ObjectSummary[]>([]);
/** True while the object catalog is being fetched: the sidebar and home list show a spinner. */
export const catalogLoading = shallowRef(false);
let pending: Promise<ObjectSummary[]> | undefined;
let generation = 0;
onSessionEnded(() => { generation++; objects.value = []; pending = undefined; catalogLoading.value = false; });
// The read-only flow views are queried through the API only; Setup → Flows shows flows, so no object list offers them.
const hidden = new Set(['flowdefinitionview', 'flowversionview']);
export function loadObjects(): Promise<ObjectSummary[]> {
  if (!pending) {
    const current = generation;
    catalogLoading.value = true;
    pending = sobjects().then(response => {
      const result = response.filter(o => o.queryable && !hidden.has(o.name.toLowerCase()));
      if (current === generation) objects.value = result;
      return result;
    }).catch(error => { if (current === generation) pending = undefined; throw error; })
      .finally(() => { if (current === generation) catalogLoading.value = false; });
  }
  return pending;
}
