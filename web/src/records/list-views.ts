import { api } from '../api.ts';
export type Direction = 'ASC' | 'DESC';
export interface ListFilter {
  field: string;
  operation: string;
  value: string;
}
export interface ViewWrite {
  developerName: string;
  label: string;
  visibility: 'Private' | 'Everyone';
  filterScope: 'Everything' | 'Mine';
  filters: ListFilter[];
  columns: string[];
  sortField: string;
  sortDirection: Direction;
}
export interface ListView extends ViewWrite {
  id: string;
  builtin: 'All' | 'Mine' | 'Recent' | null;
  ownedByMe: boolean;
}
export interface ViewDescription {
  columns: { fieldNameOrPath: string; hidden: boolean; sortable: boolean }[];
}
export interface ViewQuery {
  query: string;
  recentIds?: string[];
}
export const viewPath = (object: string, id?: string): string =>
  `candidate/sobjects/${encodeURIComponent(object)}/listviews${id ? `/${encodeURIComponent(id)}` : ''}`;
export const loadViews = (object: string): Promise<ListView[]> =>
  api<{ listviews: ListView[] }>(viewPath(object)).then((r) => r.listviews);
export const describeView = (
  object: string,
  id: string,
): Promise<ViewDescription> =>
  api(
    `sobjects/${encodeURIComponent(object)}/listviews/${encodeURIComponent(id)}/describe`,
  );
export const viewQuery = (
  object: string,
  id: string,
  sort?: string,
  direction?: Direction,
): Promise<ViewQuery> =>
  api(
    `${viewPath(object, id)}/soql${sort ? `?sort=${encodeURIComponent(sort)}&direction=${direction}` : ''}`,
  );
export const saveView = (
  object: string,
  data: Partial<ViewWrite>,
  id?: string,
): Promise<{ id: string } | undefined> =>
  api(viewPath(object, id), id ? 'PATCH' : 'POST', data);
export const deleteView = (object: string, id: string): Promise<void> =>
  api(viewPath(object, id), 'DELETE');
