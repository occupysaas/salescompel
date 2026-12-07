import { ApiError, type Field, type RecordData } from '../api.ts';
import {
  browserStorage,
  readPreference,
  writePreference,
} from '../preferences-core.ts';
import type { ControlValue } from './fields.ts';
import type { ListView, ViewWrite } from './list-views.ts';
export function viewGroups(views: ListView[]) {
  return [
    { key: 'listView.builtins', views: views.filter((v) => v.builtin) },
    {
      key: 'listView.myViews',
      views: views.filter((v) => !v.builtin && v.ownedByMe),
    },
    {
      key: 'listView.sharedViews',
      views: views.filter((v) => !v.builtin && !v.ownedByMe),
    },
  ];
}
export class ListViewState {
  items: ListView[] = [];
  selected: ListView | null = null;
  supported = false;
  initialize(
    object: string,
    items: ListView[] | null,
    preferred?: string,
  ): void {
    this.items = items ?? [];
    this.supported = items !== null;
    const id =
      preferred ??
      readPreference(
        browserStorage(),
        `salescompel.listView.${object}`,
        this.items.map((v) => v.id),
        this.items[0]?.id ?? '',
      );
    this.selected =
      this.items.find((v) => v.id === id) ?? this.items[0] ?? null;
  }
  select(object: string, id: string): void {
    this.selected = this.items.find((v) => v.id === id) ?? null;
    if (this.selected)
      writePreference(browserStorage(), `salescompel.listView.${object}`, id);
  }
}
export function operators(field: Field): string[] {
  if (field.type === 'multipicklist') return ['includes', 'excludes'];
  if (
    field.filterable === false ||
    ['address', 'location', 'base64'].includes(field.type)
  )
    return [];
  const result = ['equals', 'notEqual'];
  if (!['textarea', 'boolean', 'picklist'].includes(field.type))
    result.push('lessThan', 'greaterThan', 'lessOrEqual', 'greaterOrEqual');
  if (['string', 'textarea', 'email', 'phone', 'url'].includes(field.type))
    result.push('contains', 'notContain', 'startsWith');
  return result;
}
export function controlValue(field: Field, value: string): ControlValue {
  if (field.type === 'boolean') return value === 'true';
  if (['multipicklist', 'picklist'].includes(field.type))
    return value ? value.split(',') : [];
  return value;
}
export function filterValue(value: ControlValue): string {
  return Array.isArray(value) ? value.join(',') : String(value ?? '');
}
export function writeView(view: ListView, copy = false): Partial<ViewWrite> {
  if (view.builtin && !copy) return { columns: [...view.columns] };
  return {
    developerName: view.developerName,
    label: view.label,
    visibility: copy ? 'Private' : view.visibility,
    filterScope: view.filterScope,
    filters: view.filters.map((f) => ({ ...f })),
    columns: [...view.columns],
    sortField: view.sortField,
    sortDirection: view.sortDirection,
  };
}
export function filterError(error: unknown): {
  key: string;
  row?: number;
  code: string;
} {
  const code = error instanceof ApiError ? error.code : 'REQUEST_FAILED';
  if (
    error instanceof ApiError &&
    error.code === 'FIELD_INTEGRITY_EXCEPTION' &&
    error.filterIndex !== undefined
  ) {
    return { key: 'listView.invalidFilter', row: error.filterIndex - 1, code };
  }
  return {
    key:
      code === 'INSUFFICIENT_ACCESS_OR_READONLY'
        ? 'listView.denied'
        : 'listView.saveError',
    code,
  };
}
export function orderRecent(rows: RecordData[], ids: string[]): RecordData[] {
  const byID = new Map(rows.map((row) => [String(row.Id), row]));
  return ids.flatMap((id) => (byID.has(id) ? [byID.get(id)!] : []));
}

export function canEditView(view: ListView | null): boolean {
  return !!view && (!!view.builtin || view.ownedByMe);
}
export function canDeleteView(view: ListView): boolean {
  return !!view.id && !view.builtin && view.ownedByMe;
}
export function editorView(state: {
  views: { selected: ListView | null };
}): ListView | null {
  const view = state.views.selected;
  return view
    ? {
        ...view,
        columns: [...view.columns],
        filters: view.filters.map((f) => ({ ...f })),
      }
    : null;
}

export function draftChanged(initial: ListView, draft: ListView): boolean {
  const shape = (v: ListView) =>
    JSON.stringify([
      v.label,
      v.developerName,
      v.visibility,
      v.filterScope,
      v.filters,
      v.columns,
      v.sortField,
      v.sortDirection,
    ]);
  return shape(initial) !== shape(draft);
}
