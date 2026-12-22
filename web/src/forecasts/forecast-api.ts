// Client for the Forecasts page (Plan 81). Everything is read with SOQL: the role hierarchy, the calculated
// forecast items, quotas, manager adjustments and the opportunities behind a number. Adjustments are written
// through the record API.
import { api, ApiError } from '../api.ts';
import { queryLocator } from '../records/query-locator.ts';

export type Request = (path: string, method?: string, data?: unknown) => Promise<unknown>;
/** The single-category rollups, in the order the page shows them. */
export const forecastCategories = ['ClosedOnly', 'CommitOnly', 'BestCaseOnly', 'PipelineOnly'] as const;
export type ForecastCategory = typeof forecastCategories[number];
/** Opportunity.ForecastCategoryName of each rollup. */
export const categoryNames: Record<ForecastCategory, string> = { ClosedOnly: 'Closed', CommitOnly: 'Commit', BestCaseOnly: 'Best Case', PipelineOnly: 'Pipeline' };
/** The rollups a manager can adjust. */
export const adjustable: ForecastCategory[] = ['CommitOnly', 'BestCaseOnly'];

export interface ForecastUser { id: string; name: string; roleId: string | null; active: boolean }
export interface ForecastRole { id: string; parentId: string | null }
export interface ForecastItem { ownerId: string; periodId: string; category: ForecastCategory; amount: number; hasAdjustment: boolean }
export interface ForecastQuota { ownerId: string; periodId: string; amount: number }
export interface ForecastAdjustment { id: string; ownerId: string; forecastOwnerId: string; periodId: string; category: ForecastCategory; amount: number; note: string }
/** currency is the opportunity's own, where the org has several; its amount is not converted. */
export interface ForecastOpportunity { id: string; name: string; account: string; owner: string; amount: number | null; currency: string; closeDate: string; stage: string }

/** How many owners one opportunity query names, and how many opportunities it lists. */
export const ownerLimit = 150;
export const opportunityLimit = 200;
type Row = Record<string, any>;
const enc = encodeURIComponent;
const list = (ids: string[]) => ids.map(id => `'${id.replace(/[^A-Za-z0-9]/g, '')}'`).join(', ');

/** The ID of a calendar month's Period: '026000000' + YYYYMM + 'AAA'. month is 1 to 12. */
export const monthPeriodId = (year: number, month: number) => `026000000${year}${String(month).padStart(2, '0')}AAA`;

export const forecastApi = (request: Request = api) => {
  // Every page of a result: a quarter of a large team is more than one.
  const query = async (soql: string): Promise<Row[]> => {
    const out: Row[] = [];
    for (let path = `query?q=${enc(soql)}`; path;) {
      const page = (await request(path)) as { records?: Row[]; nextRecordsUrl?: string };
      out.push(...page.records ?? []);
      path = page.nextRecordsUrl ? queryLocator(page.nextRecordsUrl) : '';
    }
    return out;
  };
  // Opportunity.CurrencyIsoCode exists only where the org has several currencies; learned on the first query.
  let currencies: boolean | undefined;
  return {
    roles: async (): Promise<ForecastRole[]> => (await query('SELECT Id, ParentRoleId FROM UserRole')).map(r => ({ id: r.Id, parentId: r.ParentRoleId ?? null })),
    /** Every user, inactive ones too: their opportunities still count in the forecasts above them. */
    users: async (): Promise<ForecastUser[]> =>
      (await query('SELECT Id, Name, UserRoleId, IsActive FROM User ORDER BY Name')).map(r => ({ id: r.Id, name: r.Name ?? '', roleId: r.UserRoleId ?? null, active: r.IsActive !== false })),
    items: async (periods: string[]): Promise<ForecastItem[]> =>
      (await query(`SELECT OwnerId, PeriodId, ForecastingItemCategory, ForecastAmount, HasAdjustment FROM ForecastingItem WHERE PeriodId IN (${list(periods)})`)).map(r => ({
        ownerId: r.OwnerId, periodId: r.PeriodId, category: r.ForecastingItemCategory, amount: Number(r.ForecastAmount ?? 0), hasAdjustment: r.HasAdjustment === true,
      })),
    quotas: async (periods: string[]): Promise<ForecastQuota[]> =>
      (await query(`SELECT QuotaOwnerId, PeriodId, QuotaAmount FROM ForecastingQuota WHERE PeriodId IN (${list(periods)})`)).map(r => ({
        ownerId: r.QuotaOwnerId, periodId: r.PeriodId, amount: Number(r.QuotaAmount ?? 0),
      })),
    adjustments: async (periods: string[]): Promise<ForecastAdjustment[]> =>
      (await query(`SELECT Id, OwnerId, ForecastOwnerId, PeriodId, ForecastingItemCategory, AdjustedAmount, AdjustmentNote FROM ForecastingAdjustment WHERE PeriodId IN (${list(periods)})`)).map(r => ({
        id: r.Id, ownerId: r.OwnerId, forecastOwnerId: r.ForecastOwnerId, periodId: r.PeriodId, category: r.ForecastingItemCategory, amount: Number(r.AdjustedAmount ?? 0), note: r.AdjustmentNote ?? '',
      })),
    /** The opportunities of these owners that close from start to end (YYYY-MM-DD) in one forecast category, largest first. */
    opportunities: async (owners: string[], category: ForecastCategory, start: string, end: string): Promise<ForecastOpportunity[]> => {
      const soql = (currency: boolean) => `SELECT Id, Name, Account.Name, Owner.Name, Amount${currency ? ', CurrencyIsoCode' : ''}, CloseDate, StageName FROM Opportunity WHERE CloseDate >= ${start} AND CloseDate <= ${end}`
        + ` AND ForecastCategoryName = '${categoryNames[category]}' AND OwnerId IN (${list(owners)}) ORDER BY Amount DESC NULLS LAST LIMIT ${opportunityLimit + 1}`;
      const page = async (text: string) => ((await request(`query?q=${enc(text)}`)) as { records?: Row[] }).records ?? [];
      let found: Row[];
      try {
        found = await page(soql(currencies !== false));
        currencies ??= true;
      } catch (e) {
        if (currencies !== undefined || !(e instanceof ApiError) || e.code !== 'INVALID_FIELD') throw e;
        currencies = false;
        found = await page(soql(false));
      }
      return found.map(r => ({
        id: r.Id, name: r.Name ?? '', account: r.Account?.Name ?? '', owner: r.Owner?.Name ?? '', amount: r.Amount === null || r.Amount === undefined ? null : Number(r.Amount),
        currency: r.CurrencyIsoCode ?? '', closeDate: r.CloseDate ?? '', stage: r.StageName ?? '',
      }));
    },
    adjust: (forecastOwnerId: string, startDate: string, category: ForecastCategory, amount: string, note: string) =>
      request('sobjects/ForecastingAdjustment', 'POST', { ForecastOwnerId: forecastOwnerId, StartDate: startDate, ForecastingItemCategory: category, AdjustedAmount: amount, ...(note ? { AdjustmentNote: note } : {}) }),
    changeAdjustment: (id: string, amount: string, note: string) => request(`sobjects/ForecastingAdjustment/${enc(id)}`, 'PATCH', { AdjustedAmount: amount, AdjustmentNote: note || null }),
    removeAdjustment: (id: string) => request(`sobjects/ForecastingAdjustment/${enc(id)}`, 'DELETE'),
  };
};
export type ForecastApi = ReturnType<typeof forecastApi>;
