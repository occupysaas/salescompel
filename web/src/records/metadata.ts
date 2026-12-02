import { api, type Description, type ObjectSummary } from '../api.ts';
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
function cached<T>(path: string): Promise<T> {
  const found = cache.get(path);
  if (found) return found as Promise<T>;
  const request = api<T>(path).catch(error => {
    if (cache.get(path) === request) cache.delete(path);
    throw error;
  });
  cache.set(path, request);
  return request;
}
export const describe = (object: string): Promise<Description> => cached(`sobjects/${encodeURIComponent(object)}/describe`);
export const layouts = (object: string): Promise<DescribeLayout> => cached(`sobjects/${encodeURIComponent(object)}/describe/layouts`);
export const sobjects = (): Promise<ObjectSummary[]> => cached<{ sobjects: ObjectSummary[] }>('sobjects').then(r => r.sobjects);
