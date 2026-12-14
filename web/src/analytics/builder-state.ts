import { limitCode } from '../records/errors.ts';
import { api, ApiError, type Field } from '../api.ts';
import { operators } from '../records/list-view-state.ts';
import { permissionsPath, type AnalyticsPermissions, reportPath, type Definition, type Report, type ReportField, type Result, type Grouping, type Measure } from './api.ts';
type Request = (path: string, method?: string, body?: unknown) => Promise<unknown>;
type Part = 'filters' | 'groupings' | 'measures';
export const granularities = (field?: ReportField): string[] => field && ['date', 'datetime'].includes(field.type) ? ['Day', 'Month', 'Quarter', 'Year'] : [];
export function filterField(field: ReportField): Field {
  return { name: field.path, label: field.label, type: field.type, nillable: true, createable: false, updateable: false, length: 0 };
}
const fresh = (object = ''): Definition => ({ object, format: 'Tabular', columns: [], scope: 'Everything', filters: [], groupings: [], measures: [], showDetails: false, sortPath: '', sortDirection: '' });
const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v));
const message = (e: unknown) => limitCode(e) ?? (e instanceof ApiError ? e.message : 'REQUEST_FAILED');
export class BuilderState {
  definition: Definition = fresh(); fields: ReportField[] = [];
  id = ''; label = ''; developerName = ''; description = ''; folder: 'Private' | 'Public' = 'Private';
  hiddenPaths: string[] = []; canEdit = true; canUsePublic = false;
  loading = false; saving = false; previewing = false; error = ''; previewError = ''; result: Result | null = null;
  private request: Request; private timer?: ReturnType<typeof setTimeout>;
  private version = 0; private previewVersion = 0; private snapshot = '';
  constructor(request: Request = api) { this.request = request; }
  private fingerprint() { return JSON.stringify({ label: this.label, developerName: this.developerName, description: this.description, folder: this.folder, definition: this.definition }); }
  /** True when the form differs from the last loaded or saved state; never before the first load completes. */
  get dirty(): boolean { return !!this.snapshot && this.fingerprint() !== this.snapshot; }
  get canAddColumn() { return this.definition.columns.length < 30; }
  get canAddFilter() { return (this.definition.filters?.length ?? 0) < 10; }
  get canAddGrouping() { return this.definition.format === 'Summary' && (this.definition.groupings?.length ?? 0) < 2; }
  get canAddMeasure() { return (this.definition.measures?.length ?? 0) < 5; }
  get canSave() { return !this.loading && !this.saving && this.canEdit && !!this.label.trim() && !!this.developerName.trim() && this.definition.columns.length > 0 && (this.definition.format !== 'Summary' || !!this.definition.groupings?.length); }
  // A new report cannot recover a stored hidden filter's redacted value.
  get canCopy() { return !this.loading && !this.saving && !this.hiddenPaths.length && !!this.label.trim() && !!this.developerName.trim() && !!this.definition.columns.length && (this.definition.format !== 'Summary' || !!this.definition.groupings?.length); }
  isHidden(path?: string) { return !!path && this.hiddenPaths.includes(path); }
  cancel() { this.version++; this.stopPreview(); }
  private stopPreview() { clearTimeout(this.timer); this.previewVersion++; this.previewing = false; this.result = null; this.previewError = ''; }
  async load(id?: string, object = ''): Promise<void> {
    this.cancel(); const version = this.version;
    this.loading = true; this.saving = false; this.error = ''; this.id = ''; this.hiddenPaths = []; this.fields = [];
    this.definition = fresh(object); this.label = ''; this.developerName = ''; this.description = ''; this.folder = 'Private'; this.canEdit = true; this.canUsePublic = false;
    try {
      if (id) {
        const report = await this.request(reportPath(id)) as Report;
        if (version !== this.version) return;
        this.id = report.id; this.label = report.label; this.developerName = report.developerName;
        this.description = report.description; this.folder = report.folder; this.canEdit = report.canEdit;
        this.hiddenPaths = [...(report.hiddenPaths ?? [])]; this.definition = clone(report.definition);
        this.definition.showDetails ??= this.definition.format === 'Summary';
      }
      const [fields, permissions] = await Promise.all([
        this.definition.object ? this.request(`candidate/reports/fields?object=${encodeURIComponent(this.definition.object)}`) : Promise.resolve([]),
        this.request(permissionsPath),
      ]);
      if (version !== this.version) return;
      this.fields = fields as ReportField[];
      this.canUsePublic = !!(permissions as AnalyticsPermissions).createCustomizeReports && !!(permissions as AnalyticsPermissions).manageReportsInPubFolders;
      if (!id && this.fields.length) this.definition.columns = [this.fields.find(f => f.path === 'Name')?.path ?? this.fields[0]!.path];
      if (this.definition.object) this.schedulePreview();
    } catch (e) { if (version === this.version) this.error = message(e); }
    finally { if (version === this.version) { this.loading = false; this.snapshot = this.fingerprint(); } }
  }
  addColumn(path: string) { if (this.canAddColumn && this.fields.some(f => f.path === path)) this.definition.columns.push(path); }
  removeColumn(index: number) { if (this.definition.columns.length > 1 && !this.isHidden(this.definition.columns[index])) { const [path] = this.definition.columns.splice(index, 1); if (this.definition.sortPath === path && !this.definition.columns.includes(path!)) this.definition.sortPath = ''; } }
  canMoveColumn(index: number, delta: number) { const next = index + delta; return next >= 0 && next < this.definition.columns.length && !this.isHidden(this.definition.columns[index]) && !this.isHidden(this.definition.columns[next]); }
  moveColumn(index: number, delta: number) { if (this.canMoveColumn(index, delta)) { const columns = this.definition.columns; [columns[index], columns[index + delta]] = [columns[index + delta]!, columns[index]!]; } }
  addFilter(path: string) { const field = this.fields.find(f => f.path === path); if (field && this.canAddFilter) (this.definition.filters ??= []).push({ field: path, operation: operators(filterField(field))[0] ?? 'equals', value: field.type === 'boolean' ? 'false' : '' }); }
  addGrouping(path: string) { const field = this.fields.find(f => f.path === path); if (field?.groupable && this.canAddGrouping) (this.definition.groupings ??= []).push({ path, order: 'ASC', ...(granularities(field).length ? { dateGranularity: 'Day' } : {}) }); }
  addMeasure(path: string) { const field = this.fields.find(f => f.path === path); if (field?.aggregatable.length && this.canAddMeasure) (this.definition.measures ??= []).push({ path, function: field.aggregatable[0] as Measure['function'] }); }
  removePart(part: Part, index: number) { const items = this.definition[part]; const item = items?.[index]; const path = item && ('field' in item ? item.field : item.path); if (item && !this.isHidden(path)) items!.splice(index, 1); }
  updateFilter(index: number, filter: NonNullable<Definition['filters']>[number]) { const items = this.definition.filters; if (items?.[index] && !this.isHidden(items[index].field) && !this.isHidden(filter.field)) items[index] = filter; }
  updateGrouping(index: number, grouping: Grouping) { const items = this.definition.groupings; if (items?.[index] && !this.isHidden(items[index].path)) items[index] = grouping; }
  updateMeasure(index: number, measure: Measure) { const items = this.definition.measures; const field = this.fields.find(f => f.path === measure.path); if (items?.[index] && !this.isHidden(items[index].path) && field?.aggregatable.includes(measure.function)) items[index] = measure; }
  setFormat(format: Definition['format']) {
    if (format === 'Tabular' && this.definition.groupings?.some(g => this.isHidden(g.path))) return;
    this.definition.format = format; this.definition.showDetails = format === 'Summary';
    if (format === 'Tabular') this.definition.groupings = [];
  }
  writeDefinition(): Definition { return clone({ ...this.definition, sortDirection: this.definition.sortPath ? (this.definition.sortDirection || 'ASC') : '', showDetails: this.definition.format === 'Summary' ? this.definition.showDetails ?? true : false }); }
  schedulePreview() {
    this.stopPreview(); const version = this.previewVersion;
    if (!this.definition.object || !this.definition.columns.length) return;
    this.timer = setTimeout(() => { void this.preview(version); }, 300);
  }
  private async preview(version: number) {
    this.previewing = true;
    try { const result = await this.request('candidate/reports/run', 'POST', this.writeDefinition()) as Result; if (version === this.previewVersion) this.result = result; }
    catch (e) { if (version === this.previewVersion) this.previewError = message(e); }
    finally { if (version === this.previewVersion) this.previewing = false; }
  }
  async save(copy = false, metadata?: { label: string; developerName: string; folder: 'Private' | 'Public' }): Promise<string | null> {
    if (!(copy ? this.canCopy : this.canSave)) return null;
    const version = this.version; this.saving = true; this.error = '';
    try {
      const create = copy || !this.id;
      const body = { developerName: this.developerName, label: this.label, description: this.description, folder: this.folder, ...(copy ? metadata : {}), definition: this.writeDefinition() };
      const response = await this.request(create ? 'candidate/reports' : reportPath(this.id), create ? 'POST' : 'PATCH', body) as { id: string } | undefined;
      if (version !== this.version) return null;
      this.snapshot = this.fingerprint();
      return create ? response!.id : this.id;
    } catch (e) { if (version === this.version) this.error = message(e); return null; }
    finally { if (version === this.version) this.saving = false; }
  }
}
