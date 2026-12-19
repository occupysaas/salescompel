// State for Setup → Territories: the models with one model's hierarchy, and one territory's users and accounts.
// Components stay thin; this holds the logic. Every message here is plain text, rendered with {{ }}, never as HTML.
import { ApiError } from '../api.ts';
import { failure } from './rule-state.ts';
import {
  territoriesApi, TerritoryLookupError, type TerritoriesApi, type Territory, type TerritoryAccount, type TerritoryDetail,
  type TerritoryModel, type TerritoryUser,
} from './territories-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;

/** The message a failed request shows; a 403 names the permission territory changes need. */
export function territoryFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.status === 403) return t('setup.territories.noAccess');
  return failure(e, t);
}

export interface TerritoryRow { territory: Territory; depth: number }
/** The territories as a hierarchy in reading order: each parent before its children, siblings by name. A
 * territory whose parent is not in the list, or that is part of a cycle, starts at the top. */
export function territoryTree(list: Territory[]): TerritoryRow[] {
  const ids = new Set(list.map(t => t.id));
  const children = new Map<string, Territory[]>();
  const sorted = [...list].sort((a, b) => a.name.localeCompare(b.name));
  for (const t of sorted) {
    const key = t.parentId && ids.has(t.parentId) ? t.parentId : '';
    children.set(key, [...children.get(key) ?? [], t]);
  }
  const out: TerritoryRow[] = [];
  const seen = new Set<string>();
  const walk = (key: string, depth: number) => {
    for (const t of children.get(key) ?? []) {
      if (seen.has(t.id)) continue;
      seen.add(t.id);
      out.push({ territory: t, depth });
      walk(t.id, depth + 1);
    }
  };
  walk('', 0);
  for (const t of sorted) if (!seen.has(t.id)) { seen.add(t.id); out.push({ territory: t, depth: 0 }); walk(t.id, 1); }
  return out;
}

export class TerritoryListState {
  models: TerritoryModel[] = []; modelId = ''; rows: TerritoryRow[] = [];
  loading = false; error = '';
  busy = false; actionError = '';
  /** What the last action did, for the status line. */
  notice = '';
  private version = 0;
  private api: TerritoriesApi; private t: Translate;
  constructor(t: Translate, api: TerritoriesApi = territoriesApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  get model(): TerritoryModel | null { return this.models.find(m => m.id === this.modelId) ?? null; }

  /** Loads the models and the hierarchy of the chosen model: the one asked for, else the one on screen, else
   * the active model, else the first. refresh keeps the rows on screen while loading. */
  async load(refresh = false, modelId = this.modelId): Promise<void> {
    const version = ++this.version;
    this.error = ''; this.loading = true;
    if (!refresh) { this.models = []; this.rows = []; }
    try {
      const models = await this.api.models();
      const chosen = models.find(m => m.id === modelId) ?? models.find(m => m.state === 'Active') ?? models[0];
      const rows = chosen ? territoryTree(await this.api.territories(chosen.id)) : [];
      if (version === this.version) Object.assign(this, { models, modelId: chosen?.id ?? '', rows });
    } catch (e) {
      if (version === this.version) { this.models = []; this.rows = []; this.error = territoryFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  select(modelId: string): Promise<void> { this.notice = ''; return this.load(true, modelId); }
  activate(model: TerritoryModel): Promise<boolean> {
    return this.run(() => this.api.setState(model.id, 'Active'), () => this.t('setup.territories.activated', { name: model.name }));
  }
  archive(model: TerritoryModel): Promise<boolean> {
    return this.run(() => this.api.setState(model.id, 'Archived'), () => this.t('setup.territories.archived', { name: model.name }));
  }
  runRules(): Promise<boolean> {
    let accounts = 0;
    return this.run(async () => { accounts = (await this.api.runRules()).accounts; }, () => this.t('setup.territories.rulesRan', { count: accounts }));
  }

  private async run(call: () => Promise<unknown>, done: () => string): Promise<boolean> {
    if (this.busy) return false;
    this.busy = true; this.actionError = ''; this.notice = '';
    try {
      await call();
      await this.load(true);
      this.notice = done();
      return true;
    } catch (e) {
      this.actionError = territoryFailure(e, this.t);
      return false;
    } finally { this.busy = false; }
  }
}

export class TerritoryDetailState {
  id = ''; detail: TerritoryDetail | null = null;
  loading = false; loadError = ''; missing = false;
  busy = false; actionError = '';
  /** The assign forms. */
  username = ''; role = ''; accountName = '';
  private version = 0;
  private api: TerritoriesApi; private t: Translate;
  constructor(t: Translate, api: TerritoriesApi = territoriesApi()) { this.t = t; this.api = api; }
  cancel(): void { this.version++; }
  /** Assignments can change while the model is not archived. */
  get editable(): boolean { return !!this.detail && this.detail.modelState !== 'Archived'; }

  async load(id = this.id, refresh = false): Promise<void> {
    const version = ++this.version;
    Object.assign(this, { id, loadError: '', missing: false, loading: true });
    if (!refresh) Object.assign(this, { detail: null, actionError: '', username: '', role: '', accountName: '' });
    try {
      const detail = await this.api.detail(id);
      if (version === this.version) { this.detail = detail; this.missing = !detail; }
    } catch (e) {
      if (version === this.version) { this.detail = null; this.loadError = territoryFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  async addUser(): Promise<boolean> {
    const username = this.username.trim();
    if (!username) { this.actionError = this.t('setup.territories.usernameRequired'); return false; }
    const done = await this.run(() => this.api.addUser(this.id, username, this.role.trim()), 'setup.territories.userNotFound', 'setup.territories.userNotFound');
    if (done) { this.username = ''; this.role = ''; }
    return done;
  }
  removeUser(row: TerritoryUser): Promise<boolean> { return this.run(() => this.api.removeUser(row.id)); }
  async addAccount(): Promise<boolean> {
    const name = this.accountName.trim();
    if (!name) { this.actionError = this.t('setup.territories.accountRequired'); return false; }
    const done = await this.run(() => this.api.addAccount(this.id, name), 'setup.territories.accountNotFound', 'setup.territories.accountSeveral');
    if (done) this.accountName = '';
    return done;
  }
  removeAccount(row: TerritoryAccount): Promise<boolean> { return this.run(() => this.api.removeAccount(row.id)); }

  private async run(call: () => Promise<unknown>, none = '', several = ''): Promise<boolean> {
    if (this.busy || !this.detail) return false;
    const version = this.version;
    this.busy = true; this.actionError = '';
    try {
      await call();
      // Another territory was opened meanwhile: its page and its forms are not this action's.
      if (version !== this.version) return false;
      await this.load(this.id, true);
      return true;
    } catch (e) {
      if (version !== this.version) return false;
      if (e instanceof TerritoryLookupError) this.actionError = this.t(e.kind === 'none' ? none : several);
      else if (e instanceof ApiError && e.code === 'DUPLICATE_VALUE') this.actionError = this.t('setup.territories.alreadyAssigned');
      else this.actionError = territoryFailure(e, this.t);
      return false;
    } finally { this.busy = false; }
  }
}
