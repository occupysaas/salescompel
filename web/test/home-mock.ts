// A made-up organization for the home page specs: every card has something to show.
import type { Page } from '@playwright/test';

const now = new Date(), iso = (d: Date) => d.toISOString().slice(0, 10);
const today = iso(now), year = now.getUTCFullYear(), month = now.getUTCMonth();
const monthsAgo = (n: number) => { const d = new Date(Date.UTC(year, month - n, 1)); return { y: d.getUTCFullYear(), m: d.getUTCMonth() + 1 }; };
const deal = (Id: string, Name: string, account: string, Amount: number, CloseDate: string, StageName: string) => ({ Id, Name, Account: { Name: account }, Amount, CloseDate, StageName });
/** Rows by a piece of the query that asks for them; the first match answers. */
const rows: [RegExp, (soql: string) => object[]][] = [
  [/FROM Organization/, () => [{ DefaultCurrencyIsoCode: 'USD' }]],
  [/FROM OpportunityStage/, () => ['Prospecting', 'Qualification', 'Needs Analysis', 'Proposal/Price Quote', 'Negotiation/Review'].map(MasterLabel => ({ MasterLabel }))],
  [/GROUP BY StageName/, () => [['Negotiation/Review', 5, 310000], ['Prospecting', 14, 260000], ['Qualification', 9, 205000], ['Needs Analysis', 6, 175000], ['Proposal/Price Quote', 3, 250000]].map(([StageName, n, total]) => ({ StageName, n, total }))],
  [/CALENDAR_MONTH/, () => [310000, 185000, 0, 240000, 96000, 142000].map((total, ago) => ({ ...monthsAgo(ago), n: 3, total })).filter(r => r.total)],
  [/^SELECT Id, Name, Account\.Name/, () => [
    deal('006000000000001AAA', 'Acme renewal', 'Acme', 48000, `${today.slice(0, 8)}01`, 'Negotiation/Review'),
    deal('006000000000002AAA', 'Global Media: 200 seats and a three-year support contract', 'Global Media International', 122500.5, today, 'Proposal/Price Quote'),
    deal('006000000000003AAA', 'Northwind pilot', 'Northwind', 9000, today, 'Qualification')]],
  [/IsWon = true AND CloseDate = THIS_MONTH/, () => [{ n: 7, total: 310000 }]],
  [/IsClosed = false AND CloseDate = THIS_MONTH/, () => [{ n: 9, total: 179500.5 }]],
  [/FROM Opportunity WHERE IsClosed = false/, soql => [soql.includes('OwnerId') ? { n: 37, total: 1200000 } : { n: 112, total: 4650000 }]],
  [/GROUP BY LeadSource/, () => [['Web', 18], ['Referral', 11], ['Trade Show', 8], ['Phone Inquiry', 5], [null, 3], ['Partner', 2], ['Purchased List', 1], ['Word of mouth', 1]].map(([LeadSource, n]) => ({ LeadSource, n }))],
  [/_WEEKS_AGO:|THIS_WEEK/, soql => [{ n: [12, 19, 9, 14, 22, 7, 16, 11][Number(/AGO:(\d)/.exec(soql)?.[1] ?? 0)] }]],
  [/FROM Lead WHERE IsConverted/, () => [{ n: 214 }]], [/FROM Lead/, () => [{ n: 49 }]],
  [/FROM ForecastingItem/, () => [['ClosedOnly', 310000], ['CommitOnly', 120000], ['BestCaseOnly', 80000], ['PipelineOnly', 260000]].map(([ForecastingItemCategory, total]) => ({ ForecastingItemCategory, total }))],
  [/FROM ForecastingQuota/, () => [{ total: 450000 }]],
  [/FROM Task/, () => [{ Id: '00T000000000001AAA', Subject: 'Send the renewal quote', ActivityDate: '2020-01-02', Priority: 'High' }, { Id: '00T000000000002AAA', Subject: 'Call Jordan back', ActivityDate: today, Priority: 'Normal' }]],
  [/^SELECT COUNT\(Id\) n FROM Campaign/, () => [{ n: 6 }]],
  [/FROM Campaign/, () => [['Spring launch', 240, 61], ['Partner webinar', 85, 40], ['Winter trade show', 132, 57]].map(([Name, NumberOfLeads, NumberOfResponses], i) => ({ Id: `70100000000000${i}AAA`, Name, Status: 'In Progress', NumberOfLeads, NumberOfResponses }))],
];
const labels: Record<string, string> = { Opportunity: 'Opportunities', OpportunityStage: 'Opportunity Stages', ForecastingItem: 'Forecasting Items', Account: 'Accounts', Contact: 'Contacts', Lead: 'Leads', Campaign: 'Campaigns', Task: 'Tasks', Quote: 'Quotes', Product2: 'Products', Pricebook2: 'Price Books' };
const recent = (type: string, names: string[]) => names.map((Name, i) => ({ attributes: { type }, Id: `${type === 'Contact' ? '003' : '001'}00000000000${i}AAA`, Name }));

export interface HomeMock { language?: string; /** Answers a query itself, with a status and a body; undefined leaves it to the mock. */ answer?: (soql: string) => { statusCode: number; result: unknown } | undefined }
/** Answers the app's requests; returns the queries it was asked, batch by batch. */
export async function homeApi(page: Page, { language = 'en_US', answer }: HomeMock = {}): Promise<string[][]> {
  const batches: string[][] = [];
  await page.route('**/candidate/session/token', route => route.fulfill({ json: { accessToken: 'mock', expiresIn: 300,
    user: { id: '005000000000001AAA', name: 'Test user', username: 'test@example.invalid', language, locale: language, timeZone: 'UTC' } } }));
  await page.route('**/services/data/v65.0/**', route => {
    const url = decodeURIComponent(route.request().url());
    if (url.endsWith('/composite/batch')) {
      const asked = (route.request().postDataJSON().batchRequests as { url: string }[]).map(r => decodeURIComponent(r.url.split('?q=')[1]!));
      batches.push(asked);
      const results = asked.map(soql => answer?.(soql) ?? (soql.includes('CurrencyIsoCode, CloseDate')
        ? { statusCode: 400, result: [{ errorCode: 'INVALID_FIELD', message: 'one currency' }] }
        : { statusCode: 200, result: { records: rows.find(([match]) => match.test(soql))?.[1](soql) ?? [] } }));
      return route.fulfill({ json: { hasErrors: results.some(r => r.statusCode !== 200), results } });
    }
    if (url.endsWith('/sobjects')) return route.fulfill({ json: { sobjects: Object.entries(labels).map(([name, labelPlural]) => ({ name, label: labelPlural.replace(/s$/, ''), labelPlural, queryable: true, createable: true })) } });
    if (url.includes('/recent?')) return route.fulfill({ json: [...recent('Contact', ['Jordan Avery', 'Sam Okafor', 'Robin Castillo']), ...recent('Account', ['Acme', 'Northwind'])] });
    if (url.endsWith('/listEmails')) return route.fulfill({ json: [9, 14].map((total, i) => ({ id: `list${i}`, object: 'Contact', createdDate: `2026-12-1${i}T10:00:00.000+0000`, status: 'Sent', total, sent: total - 2, failed: 1, skipped: 1, pending: 0, queued: 0, unknown: 0 })) });
    if (url.includes('/validationRules')) return route.fulfill({ json: { validationRules: [] } });
    return route.fulfill({ json: { records: [], done: true, totalSize: 0 } });
  });
  return batches;
}
