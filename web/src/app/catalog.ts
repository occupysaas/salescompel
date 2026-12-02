import { shallowRef } from 'vue';
import { api, type ObjectSummary } from '../api';
import { onSessionEnded } from '../session';
export const objects = shallowRef<ObjectSummary[]>([]);
let pending: Promise<ObjectSummary[]> | undefined;
let generation = 0;
onSessionEnded(() => { generation++; objects.value = []; pending = undefined; });
export function loadObjects(): Promise<ObjectSummary[]> {
  if (!pending) {
    const current = generation;
    pending = api<{ sobjects: ObjectSummary[] }>("sobjects").then(response => {
      const result = response.sobjects.filter(o => o.queryable);
      if (current === generation) objects.value = result;
      return result;
    }).catch(error => { if (current === generation) pending = undefined; throw error; });
  }
  return pending;
}
