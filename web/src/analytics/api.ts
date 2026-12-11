import { api } from '../api.ts';
export type Folder = '' | 'Private' | 'Public';
export interface Measure { path: string; function: 'SUM' | 'AVG' | 'MIN' | 'MAX' }
export interface Grouping { path: string; order: 'ASC' | 'DESC'; dateGranularity?: string }
export interface Definition {
  object: string; format: 'Tabular' | 'Summary'; columns: string[];
  scope: 'Everything' | 'Mine'; measures?: Measure[] | null; groupings?: Grouping[] | null;
  filters?: { field: string; operation: string; value: string }[] | null;
  sortPath?: string; sortDirection?: string; showDetails?: boolean;
}
export interface AnalyticsRow {
  id: string; label: string; description: string; folder: 'Private' | 'Public';
  ownedByMe: boolean; canEdit: boolean; lastModifiedDate: string;
}
export interface Report extends AnalyticsRow { definition: Definition; developerName: string; hiddenPaths?: string[]; lastRunDate: string | null }
export interface Column { path: string; label: string; type: string }
export interface ReportField extends Column { groupable: boolean; aggregatable: string[]; children: boolean }
export type Cell = string | number | boolean | null | { id: string; name: string | null };
export interface Totals { count: number; measures: (string | null)[] }
export interface Group extends Totals { key: string[]; label: string[]; groups: Group[]; rows: Cell[][] | null }
export interface Result {
  columns: Column[]; hiddenColumns: string[]; groupings: Grouping[] | null;
  groups: Group[]; rows: Cell[][] | null; total: Totals; truncated: boolean;
  /** Multi-currency orgs: the currency of the currency totals (the viewer's). */
  currencyIsoCode?: string;
}
export type Kind = 'reports' | 'dashboards';
export function listPath(kind: Kind, folder: Folder, query: string): string {
  const params = new URLSearchParams();
  if (folder) params.set('folder', folder);
  if (query) params.set('q', query);
  return `candidate/${kind}${params.size ? `?${params}` : ''}`;
}
export const reportPath = (id: string) => `candidate/reports/${encodeURIComponent(id)}`;
export const loadReport = (id: string): Promise<Report> => api(reportPath(id));
export const runReport = (id: string): Promise<Result> => api(`${reportPath(id)}/run`, 'POST');
export const reportFields = (object: string): Promise<ReportField[]> => api(`candidate/reports/fields?object=${encodeURIComponent(object)}`);

export interface AnalyticsPermissions {
  runReports: boolean; createCustomizeReports: boolean; createCustomizeDashboards: boolean;
  manageReportsInPubFolders: boolean; manageDashbdsInPubFolders: boolean;
}
export const permissionsPath = 'candidate/analytics/permissions';
export interface DashboardComponent { type: 'Metric' | 'Table' | 'BarChart'; title?: string; reportId: string; measure: number; sortDir?: '' | 'ASC' | 'DESC' }
export interface Dashboard extends AnalyticsRow { developerName: string; components: DashboardComponent[] }
export interface ComponentRow { label: string; value: string | null }
export interface ComponentResult { status: 'ok' | 'noAccess' | 'deleted' | 'error'; value: string | null; rows: ComponentRow[]; more: number; error?: { message: string; errorCode: string } }
export interface DashboardRun { ranAt: string; components: ComponentResult[] }
export const dashboardPath = (id: string) => `candidate/dashboards/${encodeURIComponent(id)}`;
