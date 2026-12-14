import { api, ApiError, type Description, type ObjectSummary } from '../api.ts';
import { onSessionEnded } from '../session.ts';
export interface LayoutItem {
  label?: string;
  editableForNew?: boolean;
  editableForUpdate?: boolean;
  required?: boolean;
  placeholder?: boolean;
  layoutComponents?: { type: string; value: string }[];
}
export interface LayoutSection {
  heading?: string;
  useHeading?: boolean;
  columns?: number;
  rows?: number;
  layoutRows: { layoutItems: LayoutItem[] }[];
}
export interface RelatedList {
  name: string; label: string; sobject: string; field: string;
  columns: { field?: string; name: string; label: string }[];
  limitRows?: number; sort?: { column: string; ascending: boolean }[];
}
export interface DescribeLayout {
  layouts: { id?: string; detailLayoutSections: LayoutSection[]; editLayoutSections?: LayoutSection[]; relatedLists?: RelatedList[] }[];
  recordTypeMappings?: unknown[];
  recordTypeSelectorRequired?: boolean;
}
const cache = new Map<string, Promise<unknown>>();
onSessionEnded(() => { cache.clear(); });
/** Reads metadata; a throttled read waits as the server says, up to ten seconds, and is sent once more. */
async function read<T>(path: string): Promise<T> {
  try { return await api<T>(path); }
  catch (error) {
    const wait = error instanceof ApiError ? error.retryAfter : undefined;
    if (!wait || wait > 10) throw error;
    await new Promise(resolve => setTimeout(resolve, wait * 1000));
    return api<T>(path);
  }
}
function cached<T>(path: string): Promise<T> {
  const found = cache.get(path);
  if (found) return found as Promise<T>;
  const request = read<T>(path).catch(error => {
    if (cache.get(path) === request) cache.delete(path);
    throw error;
  });
  cache.set(path, request);
  return request;
}
export const describe = (object: string): Promise<Description> => cached(`sobjects/${encodeURIComponent(object)}/describe`);
export const layouts = (object: string): Promise<DescribeLayout> => cached(`sobjects/${encodeURIComponent(object)}/describe/layouts`);
export const sobjects = (): Promise<ObjectSummary[]> => cached<{ sobjects: ObjectSummary[] }>('sobjects').then(r => r.sobjects);
