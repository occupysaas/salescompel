// The queries behind the home pages, by card. Date words such as THIS_MONTH are left to the server, which reads them
// in the person's time zone; its date functions are UTC, so weeks are counted one by one and never by day.
import { monthPeriodId } from '../forecasts/forecast-api.ts';

export type Scope = 'mine' | 'all';
export interface HomeContext { userId: string; scope: Scope; /** YYYY-MM-DD in the person's time zone. */ today: string }
/** object is the one a person must be able to query for the card to show. */
export interface HomeQuery { object: string; soql: string; /** Only helps another card: it is not something to show. */ helper?: true; /** The query it is hidden with, for an object that answers without rows where access is missing. */ needs?: string }
export type Queries = Record<string, HomeQuery>;

/** How many records a list shows; its query asks for one more, to know whether there are others. */
export const listLimit = 5;
/** How many months and weeks the charts cover, this one included. */
export const months = 6, weeks = 8;

/** The calendar day of now in a time zone; the browser's own when the zone is unknown. */
export function todayIn(timeZone: string, now: Date): string {
  const day = (zone?: string) => {
    const parts = new Intl.DateTimeFormat('en-US', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit', calendar: 'gregory', numberingSystem: 'latn' }).formatToParts(now);
    return ['year', 'month', 'day'].map(type => parts.find(p => p.type === type)!.value).join('-');
  };
  try { return day(timeZone || undefined); } catch { return day(); }
}

const id = (value: string) => `'${value.replace(/[^A-Za-z0-9]/g, '')}'`;
const mine = (c: HomeContext) => c.scope === 'mine' ? ` AND OwnerId = ${id(c.userId)}` : '';
const deals = (soql: string): HomeQuery => ({ object: 'Opportunity', soql });
const leads = (soql: string): HomeQuery => ({ object: 'Lead', soql });

const pipeline = (c: HomeContext) => deals(`SELECT COUNT(Id) n, SUM(Amount) total FROM Opportunity WHERE IsClosed = false${mine(c)}`);
const closing = (c: HomeContext) => deals(`SELECT COUNT(Id) n, SUM(Amount) total FROM Opportunity WHERE IsClosed = false AND CloseDate = THIS_MONTH${mine(c)}`);
const wonByMonth = (c: HomeContext) => deals('SELECT CALENDAR_YEAR(CloseDate) y, CALENDAR_MONTH(CloseDate) m, COUNT(Id) n, SUM(Amount) total FROM Opportunity'
  + ` WHERE IsWon = true AND CloseDate >= LAST_N_MONTHS:${months - 1} AND CloseDate <= THIS_MONTH${mine(c)} GROUP BY CALENDAR_YEAR(CloseDate), CALENDAR_MONTH(CloseDate)`);
const newLeads = (filter = '') => leads(`SELECT COUNT(Id) n FROM Lead WHERE CreatedDate = THIS_MONTH${filter}`);
const leadSources = (filter = '') => leads(`SELECT LeadSource, COUNT(Id) n FROM Lead WHERE CreatedDate = THIS_MONTH${filter} GROUP BY LeadSource`);
const tasks = (c: HomeContext): HomeQuery => ({ object: 'Task',
  soql: `SELECT Id, Subject, ActivityDate, Priority FROM Task WHERE IsClosed = false AND ActivityDate <= TODAY AND OwnerId = ${id(c.userId)} ORDER BY ActivityDate, Id LIMIT ${listLimit + 1}` });
/** Opportunity.CurrencyIsoCode exists only where the organization has several currencies, so the list is asked for both ways. */
const closingDeals = (c: HomeContext, currency: boolean) => deals(`SELECT Id, Name, Account.Name, Amount${currency ? ', CurrencyIsoCode' : ''}, CloseDate, StageName FROM Opportunity`
  + ` WHERE IsClosed = false AND CloseDate = THIS_MONTH${mine(c)} ORDER BY CloseDate, Id LIMIT ${listLimit + 1}`);

/** What the totals are in: the engine converts sums to the organization's main currency. */
const currency: HomeQuery = { object: 'Opportunity', soql: 'SELECT DefaultCurrencyIsoCode FROM Organization', helper: true };

export const homeQueries = (c: HomeContext): Queries => ({
  currency,
  pipeline: pipeline(c), closing: closing(c), newLeads: newLeads(mine(c)),
  wonByMonth: wonByMonth(c), leadSources: leadSources(mine(c)), tasks: tasks(c),
});

export function salesQueries(c: HomeContext): Queries {
  const period = id(monthPeriodId(Number(c.today.slice(0, 4)), Number(c.today.slice(5, 7))));
  return {
    currency, pipeline: pipeline(c), closing: closing(c),
    won: deals(`SELECT COUNT(Id) n, SUM(Amount) total FROM Opportunity WHERE IsWon = true AND CloseDate = THIS_MONTH${mine(c)}`),
    byStage: deals(`SELECT StageName, COUNT(Id) n, SUM(Amount) total FROM Opportunity WHERE IsClosed = false${mine(c)} GROUP BY StageName`),
    stages: { ...deals('SELECT MasterLabel FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder'), helper: true },
    wonByMonth: wonByMonth(c),
    forecast: { object: 'ForecastingItem', soql: `SELECT ForecastingItemCategory, SUM(ForecastAmount) total FROM ForecastingItem WHERE OwnerId = ${id(c.userId)} AND PeriodId = ${period} GROUP BY ForecastingItemCategory`, needs: 'pipeline' },
    quota: { object: 'ForecastingItem', soql: `SELECT SUM(QuotaAmount) total FROM ForecastingQuota WHERE QuotaOwnerId = ${id(c.userId)} AND PeriodId = ${period}`, helper: true, needs: 'pipeline' },
    dealsWithCurrency: closingDeals(c, true), deals: closingDeals(c, false),
    tasks: tasks(c),
  };
}

export const marketingQueries = (_: HomeContext): Queries => ({
  activeCampaigns: { object: 'Campaign', soql: 'SELECT COUNT(Id) n FROM Campaign WHERE IsActive = true' },
  newLeads: newLeads(),
  openLeads: leads('SELECT COUNT(Id) n FROM Lead WHERE IsConverted = false'),
  leadSources: leadSources(),
  ...Object.fromEntries(Array.from({ length: weeks }, (_, ago) => [weekKey(ago), leads(`SELECT COUNT(Id) n FROM Lead WHERE CreatedDate = ${ago ? `N_WEEKS_AGO:${ago}` : 'THIS_WEEK'}`)])),
  campaigns: { object: 'Campaign', soql: `SELECT Id, Name, Status, NumberOfLeads, NumberOfResponses FROM Campaign WHERE IsActive = true ORDER BY StartDate DESC NULLS LAST, Id LIMIT ${listLimit + 1}` },
});
/** The query that counts the leads of the week this many weeks ago; 0 is this week. */
export const weekKey = (ago: number) => `week${ago}`;

export const serviceQueries = (c: HomeContext): Queries => ({ tasks: tasks(c) });
