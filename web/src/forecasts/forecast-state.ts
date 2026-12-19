// State for the Forecasts page: the signed-in user's part of the role hierarchy, one month or quarter of forecast
// numbers per person and category, and the opportunities and the manager adjustment behind one number.
// Components stay thin; this holds the logic. Every message here is plain text, rendered with {{ }}, never as HTML.
import { ApiError } from '../api.ts';
import { failure } from '../setup/rule-state.ts';
import {
  adjustable, forecastApi, forecastCategories, monthPeriodId, opportunityLimit, ownerLimit,
  type ForecastAdjustment, type ForecastApi, type ForecastCategory, type ForecastItem, type ForecastOpportunity,
  type ForecastQuota, type ForecastRole, type ForecastUser,
} from './forecast-api.ts';

type Translate = (key: string, values?: Record<string, string | number>) => string;
export type PeriodKind = 'Month' | 'Quarter';
export interface ForecastPeriod { kind: PeriodKind; year: number; /** 1 to 12, or 1 to 4. */ number: number }

/** The months (1 to 12) of a period. */
export function periodMonths(p: ForecastPeriod): number[] {
  return p.kind === 'Month' ? [p.number] : [0, 1, 2].map(i => (p.number - 1) * 3 + i + 1);
}
export const periodIds = (p: ForecastPeriod) => periodMonths(p).map(m => monthPeriodId(p.year, m));
const iso = (year: number, month: number, day: number) => `${year}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
/** The first and last day of a period, as YYYY-MM-DD. */
export function periodRange(p: ForecastPeriod): { start: string; end: string } {
  const months = periodMonths(p);
  const last = months[months.length - 1]!;
  return { start: iso(p.year, months[0]!, 1), end: iso(p.year, last, new Date(Date.UTC(p.year, last, 0)).getUTCDate()) };
}
/** The period before (-1) or after (+1) p. */
export function shiftPeriod(p: ForecastPeriod, by: number): ForecastPeriod {
  const size = p.kind === 'Month' ? 12 : 4;
  const at = p.year * size + (p.number - 1) + by;
  return { kind: p.kind, year: Math.floor(at / size), number: at - Math.floor(at / size) * size + 1 };
}
/** The period of this kind that holds a day. */
export function periodOf(kind: PeriodKind, day: Date): ForecastPeriod {
  const month = day.getMonth() + 1;
  return { kind, year: day.getFullYear(), number: kind === 'Month' ? month : Math.ceil(month / 3) };
}

export interface TeamMember { user: ForecastUser; /** 0 for the signed-in user, 1 for the roles directly below, and so on. */ depth: number }
/** The users in roles below a user's role, with how many roles below; the user comes first, at depth 0. */
export function team(me: string, users: ForecastUser[], roles: ForecastRole[]): TeamMember[] {
  const self = users.find(u => u.id === me);
  if (!self) return [];
  const out: TeamMember[] = [{ user: self, depth: 0 }];
  if (!self.roleId) return out;
  const children = new Map<string, string[]>();
  for (const r of roles) if (r.parentId) children.set(r.parentId, [...children.get(r.parentId) ?? [], r.id]);
  const seen = new Set([self.roleId]);
  const walk = (role: string, depth: number) => {
    for (const child of children.get(role) ?? []) {
      if (seen.has(child)) continue;
      seen.add(child);
      for (const u of users) if (u.roleId === child) out.push({ user: u, depth });
      walk(child, depth + 1);
    }
  };
  walk(self.roleId, 1);
  return out;
}

export interface ForecastRow {
  user: ForecastUser; depth: number;
  quota: number | null;
  amounts: Record<ForecastCategory, number>;
  adjusted: Record<ForecastCategory, boolean>;
  /** Closed as a share of the quota, 0 to 1 and above; null without a quota. */
  attainment: number | null;
}
/** One row per active team member: the items and quotas of the period's months added up. An inactive user has no
 * forecast of their own; their opportunities are in the numbers above them. */
export function forecastRows(members: TeamMember[], items: ForecastItem[], quotas: ForecastQuota[]): ForecastRow[] {
  return members.filter(m => m.user.active).map(({ user, depth }) => {
    const amounts = Object.fromEntries(forecastCategories.map(c => [c, 0])) as Record<ForecastCategory, number>;
    const adjusted = Object.fromEntries(forecastCategories.map(c => [c, false])) as Record<ForecastCategory, boolean>;
    for (const item of items) {
      if (item.ownerId !== user.id || !(item.category in amounts)) continue;
      amounts[item.category] += item.amount;
      adjusted[item.category] ||= item.hasAdjustment;
    }
    const own = quotas.filter(q => q.ownerId === user.id);
    const quota = own.length ? own.reduce((sum, q) => sum + q.amount, 0) : null;
    return { user, depth, quota, amounts, adjusted, attainment: quota ? amounts.ClosedOnly / quota : null };
  });
}

/** The message a failed request shows. */
export function forecastFailure(e: unknown, t: Translate): string {
  if (e instanceof ApiError && e.code === 'DUPLICATE_VALUE') return t('forecasts.alreadyAdjusted');
  if (e instanceof ApiError && e.status === 403) return t('forecasts.noAccess');
  return failure(e, t);
}

export interface ForecastDetail {
  row: ForecastRow; category: ForecastCategory;
  opportunities: ForecastOpportunity[];
  /** More opportunities or owners exist than the list covers. */
  partial: boolean;
  /** The adjustment of this number, when the signed-in user can read it. */
  adjustment: ForecastAdjustment | null;
  /** The signed-in user can set or change an adjustment here. */
  canAdjust: boolean;
}

export class ForecastState {
  period: ForecastPeriod;
  me = ''; currency = 'USD';
  rows: ForecastRow[] = [];
  loading = false; error = '';
  detail: ForecastDetail | null = null;
  detailLoading = false; detailError = '';
  busy = false; actionError = '';
  /** The adjustment form, and what it held when the number was opened. */
  amount = ''; note = '';
  private opened = { amount: '', note: '' };
  /** The form holds an edit that was not saved. */
  get dirty(): boolean { return !!this.detail?.canAdjust && (this.amount !== this.opened.amount || this.note !== this.opened.note); }
  private members: TeamMember[] = []; private users: ForecastUser[] = []; private roles: ForecastRole[] = [];
  private adjustments: ForecastAdjustment[] = [];
  private version = 0; private detailVersion = 0;
  private api: ForecastApi; private t: Translate;
  private who: () => Promise<{ id: string } | null>; private money: () => Promise<string>;
  constructor(t: Translate, who: () => Promise<{ id: string } | null>, money: () => Promise<string>, api: ForecastApi = forecastApi(), today = new Date()) {
    this.t = t; this.who = who; this.money = money; this.api = api; this.period = periodOf('Month', today);
  }
  cancel(): void { this.version++; this.detailVersion++; }

  /** Loads the hierarchy once and the numbers of the period; refresh keeps the rows on screen meanwhile. */
  async load(refresh = false): Promise<void> {
    const version = ++this.version;
    this.error = ''; this.loading = true;
    if (!refresh) this.rows = [];
    try {
      if (!this.members.length) {
        const [user, currency, users, roles] = await Promise.all([this.who(), this.money(), this.api.users(), this.api.roles()]);
        if (version !== this.version) return;
        Object.assign(this, { me: user?.id ?? '', currency, users, roles, members: team(user?.id ?? '', users, roles) });
      }
      const ids = periodIds(this.period);
      const [items, quotas, adjustments] = await Promise.all([this.api.items(ids), this.api.quotas(ids), this.period.kind === 'Month' ? this.api.adjustments(ids) : Promise.resolve([])]);
      if (version !== this.version) return;
      this.adjustments = adjustments;
      this.rows = forecastRows(this.members, items, quotas);
    } catch (e) {
      if (version === this.version) { this.rows = []; this.error = forecastFailure(e, this.t); }
    } finally { if (version === this.version) this.loading = false; }
  }
  show(period: ForecastPeriod): Promise<void> { this.period = period; return this.load(true); }
  /** Month or quarter: the period of the other kind that holds the start of the one on screen. */
  setKind(kind: PeriodKind): Promise<void> {
    if (kind === this.period.kind) return Promise.resolve();
    const month = periodMonths(this.period)[0]!;
    return this.show({ kind, year: this.period.year, number: kind === 'Month' ? month : Math.ceil(month / 3) });
  }
  step(by: number): Promise<void> { return this.show(shiftPeriod(this.period, by)); }

  /** Opens what is behind one number: its opportunities and, for a month, its adjustment. */
  async open(row: ForecastRow, category: ForecastCategory): Promise<void> {
    const version = ++this.detailVersion;
    const adjustment = this.adjustments.find(a => a.forecastOwnerId === row.user.id && a.category === category) ?? null;
    const canAdjust = this.period.kind === 'Month' && row.depth > 0 && adjustable.includes(category) && (!adjustment || adjustment.ownerId === this.me);
    this.detail = { row, category, opportunities: [], partial: false, adjustment, canAdjust };
    this.opened = { amount: adjustment ? String(adjustment.amount) : '', note: adjustment?.note ?? '' };
    Object.assign(this, { detailError: '', actionError: '', detailLoading: true, ...this.opened });
    try {
      const owners = team(row.user.id, this.users, this.roles).map(m => m.user.id);
      const { start, end } = periodRange(this.period);
      const found = await this.api.opportunities(owners.slice(0, ownerLimit), category, start, end);
      if (version !== this.detailVersion || !this.detail) return;
      this.detail.opportunities = found.slice(0, opportunityLimit);
      this.detail.partial = found.length > opportunityLimit || owners.length > ownerLimit;
    } catch (e) {
      if (version === this.detailVersion) this.detailError = forecastFailure(e, this.t);
    } finally { if (version === this.detailVersion) this.detailLoading = false; }
  }
  close(): void { this.detailVersion++; this.detail = null; }

  /** Sets or changes the adjustment of the open number; true when it was saved. */
  saveAdjustment(): Promise<boolean> {
    const detail = this.detail;
    const amount = this.amount.trim();
    if (!detail?.canAdjust) return Promise.resolve(false);
    if (!/^\d+(\.\d{1,2})?$/.test(amount)) { this.actionError = this.t('forecasts.amountInvalid'); return Promise.resolve(false); }
    const note = this.note.trim();
    return this.run(() => detail.adjustment
      ? this.api.changeAdjustment(detail.adjustment.id, amount, note)
      : this.api.adjust(detail.row.user.id, periodRange(this.period).start, detail.category, amount, note));
  }
  removeAdjustment(): Promise<boolean> {
    const adjustment = this.detail?.canAdjust ? this.detail.adjustment : null;
    return adjustment ? this.run(() => this.api.removeAdjustment(adjustment.id)) : Promise.resolve(false);
  }
  private async run(call: () => Promise<unknown>): Promise<boolean> {
    if (this.busy) return false;
    this.busy = true; this.actionError = '';
    try {
      await call();
      await this.load(true);
      return true;
    } catch (e) {
      this.actionError = forecastFailure(e, this.t);
      return false;
    } finally { this.busy = false; }
  }
}
