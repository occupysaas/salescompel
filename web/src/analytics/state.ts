import { api } from '../api.ts';
import { corporateCurrency } from '../records/record-data.ts';
import { errorCode } from '../records/errors.ts';
import { permissionsPath, type AnalyticsPermissions, listPath, reportPath, type AnalyticsRow, type Folder, type Kind, type Report, type Result, type ReportField } from './api.ts';
type Request = (path: string, method?: string) => Promise<unknown>;
export class AnalyticsListState {
  canCreateDashboard = false; folder: Folder = ''; query = ''; rows: AnalyticsRow[] = []; loading = false; error = '';
  private version = 0;
  readonly kind: Kind; private request: Request;
  constructor(kind: Kind, request: Request = api) { this.kind = kind; this.request = request; }
  cancel(): void { this.version++; }
  async load(): Promise<void> {
    const version = ++this.version;
    this.rows = []; this.error = ''; this.loading = true; this.canCreateDashboard = false;
    try {
      const [rows, permissions] = await Promise.all([
        this.request(listPath(this.kind, this.folder, this.query)) as Promise<AnalyticsRow[]>,
        this.kind === 'dashboards' ? this.request(permissionsPath) as Promise<AnalyticsPermissions> : Promise.resolve(null),
      ]);
      if (version === this.version) this.canCreateDashboard = !!permissions?.createCustomizeDashboards;
      if (version === this.version) this.rows = rows;
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
}
export class ReportState {
  report: Report | null = null; result: Result | null = null; fields: ReportField[] = [];
  currency = 'USD'; loading = false; error = ''; private version = 0;
  private request: Request; private loadCurrency: () => Promise<string>;
  constructor(request: Request = api, loadCurrency = corporateCurrency) { this.request = request; this.loadCurrency = loadCurrency; }
  cancel(): void { this.version++; }
  async load(id: string): Promise<void> {
    const version = ++this.version;
    this.report = null; this.result = null; this.fields = []; this.error = ''; this.loading = true;
    try {
      const report = await this.request(reportPath(id)) as Report;
      if (version !== this.version) return;
      const [result, fields, currency] = await Promise.all([
        this.request(`${reportPath(id)}/run`, 'POST') as Promise<Result>,
        this.request(`candidate/reports/fields?object=${encodeURIComponent(report.definition.object)}`) as Promise<ReportField[]>,
        this.loadCurrency().catch(() => 'USD'),
      ]);
      if (version !== this.version) return;
      this.report = report; this.result = result; this.fields = fields; this.currency = result.currencyIsoCode ?? currency;
    } catch (e) { if (version === this.version) this.error = errorCode(e); }
    finally { if (version === this.version) this.loading = false; }
  }
}
