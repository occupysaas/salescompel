import { api, ApiError } from '../api.ts';
import { limitCode } from '../records/errors.ts';
import { corporateCurrency } from '../records/record-data.ts';
import { dashboardPath, permissionsPath, type AnalyticsPermissions, type Dashboard, type DashboardComponent, type DashboardRun, type ComponentRow, type Report, type ReportField } from './api.ts';
type Request = (path: string, method?: string, body?: unknown) => Promise<unknown>;
const message = (e: unknown) => limitCode(e) ?? (e instanceof ApiError ? e.message : 'REQUEST_FAILED');

// Only chart geometry uses approximate numbers. Labels retain decimal strings.
// Normalize decimal magnitudes before converting, avoiding overflow/underflow.
export function barLayout(rows: ComponentRow[], rtl = false) {
  const decimals = rows.map(row => /^-?\d+(\.\d+)?$/.test(row.value ?? '') ? row.value! : '0');
  const magnitudes = decimals.map(v => {
    const [whole = '', fraction = ''] = v.replace('-', '').split('.');
    const first = (whole + fraction).search(/[1-9]/);
    return first < 0 ? -Infinity : whole.length - first;
  });
  const largest = Math.max(...magnitudes);
  const exponent = Number.isFinite(largest) ? largest : 0;
  const values = decimals.map(v => {
    const negative = v.startsWith('-'); const [whole = '', fraction = ''] = v.replace('-', '').split('.');
    const digits = whole + fraction; const position = whole.length - exponent;
    const scaled = position > 0 ? `${digits.slice(0, position)}.${digits.slice(position)}` : `0.${'0'.repeat(-position)}${digits}`;
    return Number(scaled) * (negative ? -1 : 1);
  });
  const min = Math.min(0, ...values), max = Math.max(0, ...values), span = max - min || 1;
  const axis = (0 - min) / span * 100;
  return { axis: rtl ? 100 - axis : axis, bars: values.map(v => {
    const x = (Math.min(0, v) - min) / span * 100, width = Math.abs(v) / span * 100;
    return { x: rtl ? 100 - x - width : x, width };
  }) };
}
export class DashboardState {
  dashboard: Dashboard | null = null; result: DashboardRun | null = null;
  loading = false; error = ''; currency = 'USD'; formats: Record<string, string> = {};
  private version = 0; private request: Request; private loadCurrency: () => Promise<string>;
  constructor(request: Request = api, loadCurrency = corporateCurrency) { this.request = request; this.loadCurrency = loadCurrency; }
  cancel() { this.version++; }
  type(component: DashboardComponent) { return component.measure === -1 ? 'int' : this.formats[`${component.reportId}:${component.measure}`] ?? 'double'; }
  async load(id: string) {
    const version = ++this.version; this.loading = true; this.error = ''; this.dashboard = null; this.result = null; this.formats = {};
    try {
      const dashboard = await this.request(dashboardPath(id)) as Dashboard;
      if (version !== this.version) return;
      // The layout shows now; each component keeps its own spinner until the run arrives.
      this.dashboard = dashboard;
      const [result, currency] = await Promise.all([this.request(`${dashboardPath(id)}/run`, 'POST') as Promise<DashboardRun>, this.loadCurrency().catch(() => 'USD')]);
      if (version !== this.version) return;
      this.dashboard = dashboard; this.result = result; this.currency = currency;
      // Missing source metadata must not suppress the server's component errors.
      const formats: Record<string, string> = {};
      await Promise.all([...new Set(dashboard.components.filter(c => c.measure >= 0).map(c => c.reportId))].map(async reportId => {
        try {
          const report = await this.request(`candidate/reports/${encodeURIComponent(reportId)}`) as Report;
          const fields = await this.request(`candidate/reports/fields?object=${encodeURIComponent(report.definition.object)}`) as ReportField[];
          report.definition.measures?.forEach((m, i) => { formats[`${reportId}:${i}`] = fields.find(f => f.path === m.path)?.type ?? 'double'; });
        } catch { /* Component errors come from the run response. */ }
      }));
      if (version === this.version) this.formats = formats;
    } catch (e) { if (version === this.version) { this.dashboard = null; this.error = message(e); } }
    finally { if (version === this.version) this.loading = false; }
  }
}
export class DashboardEditorState {
  id = ''; label = ''; developerName = ''; description = ''; folder: 'Private' | 'Public' = 'Private';
  components: DashboardComponent[] = []; reports: Report[] = []; fieldsByObject: Record<string, ReportField[]> = {}; canEdit = false; canCreate = false; canUsePublic = false;
  loading = false; saving = false; error = ''; private version = 0; private request: Request; private snapshot = '';
  constructor(request: Request = api) { this.request = request; }
  cancel() { this.version++; }
  private fingerprint() { return JSON.stringify({ label: this.label, developerName: this.developerName, description: this.description, folder: this.folder, components: this.components }); }
  /** True when the form differs from the last loaded or saved state; never before the first load completes. */
  get dirty(): boolean { return !!this.snapshot && this.fingerprint() !== this.snapshot; }
  get canAdd() { return this.components.length < 12; }
  get canSave() { return !this.loading && !this.saving && (this.id ? this.canEdit : this.canCreate) && !!this.label.trim() && !!this.developerName.trim() && this.components.length > 0 && this.components.every(c => !!c.reportId); }
  add() { if (this.canAdd) this.components.push({ type: 'Metric', reportId: '', title: '', measure: -1, sortDir: 'DESC' }); }
  remove(index: number) { this.components.splice(index, 1); }
  move(index: number, delta: number) { const next = index + delta; if (index >= 0 && index < this.components.length && next >= 0 && next < this.components.length) [this.components[index], this.components[next]] = [this.components[next]!, this.components[index]!]; }
  measureLabel(report: Report, path: string) { return this.fieldsByObject[report.definition.object]?.find(f => f.path === path)?.label ?? path; }
  selectReport(c: DashboardComponent, id: string) { c.reportId = id; c.measure = -1; }
  async load(id?: string) {
    this.cancel(); const version = this.version; this.loading = true; this.saving = false; this.error = ''; this.id = ''; this.label = ''; this.developerName = ''; this.description = ''; this.folder = 'Private'; this.components = []; this.reports = []; this.fieldsByObject = {}; this.canEdit = false; this.canCreate = false; this.canUsePublic = false;
    try {
      const [permissions, reports, dashboard] = await Promise.all([
        this.request(permissionsPath) as Promise<AnalyticsPermissions>, this.request('candidate/reports') as Promise<Report[]>,
        id ? this.request(dashboardPath(id)) as Promise<Dashboard> : Promise.resolve(null),
      ]);
      if (version !== this.version) return;
      this.canCreate = !!permissions.createCustomizeDashboards; this.canUsePublic = this.canCreate && !!permissions.manageDashbdsInPubFolders; this.reports = reports;
      if (dashboard) { this.id = dashboard.id; this.label = dashboard.label; this.developerName = dashboard.developerName; this.description = dashboard.description; this.folder = dashboard.folder; this.canEdit = dashboard.canEdit; this.components = structuredClone(dashboard.components); }
      else this.add();
      const fields: Record<string, ReportField[]> = {};
      await Promise.all([...new Set(reports.map(r => r.definition.object))].map(async object => {
        fields[object] = await this.request(`candidate/reports/fields?object=${encodeURIComponent(object)}`).catch(() => []) as ReportField[];
      }));
      if (version === this.version) this.fieldsByObject = fields;
    } catch (e) { if (version === this.version) this.error = message(e); }
    finally { if (version === this.version) { this.loading = false; this.snapshot = this.fingerprint(); } }
  }
  async save(): Promise<string | null> {
    if (!this.canSave) return null;
    const version = this.version; this.saving = true; this.error = '';
    try {
      const result = await this.request(this.id ? dashboardPath(this.id) : 'candidate/dashboards', this.id ? 'PATCH' : 'POST', { label: this.label, developerName: this.developerName, description: this.description, folder: this.folder, components: this.components }) as { id: string } | undefined;
      if (version !== this.version) return null;
      this.snapshot = this.fingerprint();
      return this.id || result!.id;
    } catch (e) { if (version === this.version) this.error = message(e); return null; }
    finally { if (version === this.version) this.saving = false; }
  }
}
