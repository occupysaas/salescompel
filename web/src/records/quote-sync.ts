import { api, ApiError, type RecordData } from '../api.ts';
import { recordId } from './layout.ts';
import { queryLocator } from './query-locator.ts';

const copiedFields = ['PricebookEntryId', 'Quantity', 'UnitPrice', 'Discount', 'Description', 'ServiceDate', 'SortOrder'];
interface Subresponse {
  referenceId: string;
  httpStatusCode: number;
  body: { id: string } | { errorCode: string; fields?: string[] }[];
}
export async function createQuote(data: RecordData): Promise<{ id: string }> {
  if (typeof data.OpportunityId !== 'string' || !recordId.test(data.OpportunityId))
    throw new ApiError(400, 'INVALID_FIELD', ['OpportunityId']);
  const base = '/services/data/v65.0/sobjects/';
  const lines: RecordData[] = [];
  const q = `SELECT ${copiedFields.join(',')} FROM OpportunityLineItem WHERE OpportunityId = '${data.OpportunityId}' ORDER BY Id`;
  let path = 'query?q=' + encodeURIComponent(q);
  while (path) {
    const page = await api<{ records: RecordData[]; nextRecordsUrl?: string }>(path);
    for (const row of page.records) {
      const body = Object.fromEntries(copiedFields.map(field => [field, row[field]]));
      lines.push({ ...body, QuoteId: '@{quote.id}' });
    }
    path = page.nextRecordsUrl ? queryLocator(page.nextRecordsUrl) : '';
  }
  // A Composite can hold 25 subrequests, including up to five 200-record collections.
  const requests = [{ method: 'POST', url: base + 'Quote', referenceId: 'quote', body: data }];
  let i = 0;
  while (lines.length - i > 25 - requests.length && requests.length <= 5) {
    const records = lines.slice(i, i + 200).map(body => ({ attributes: { type: 'QuoteLineItem' }, ...body }));
    requests.push({ method: 'POST', url: '/services/data/v65.0/composite/sobjects', referenceId: 'lines' + i,
      body: { allOrNone: true, records } });
    i += records.length;
  }
  if (lines.length - i > 25 - requests.length) throw new ApiError(400, 'LIMIT_EXCEEDED');
  for (; i < lines.length; i++) {
    requests.push({ method: 'POST', url: base + 'QuoteLineItem', referenceId: 'line' + i, body: lines[i]! });
  }
  const { compositeResponse } = await api<{ compositeResponse: Subresponse[] }>('composite', 'POST', {
    allOrNone: true, compositeRequest: requests,
  });
  const failures = compositeResponse.filter(r => r.httpStatusCode >= 400);
  const failed = failures.find(r => Array.isArray(r.body) && r.body[0]?.errorCode !== 'PROCESSING_HALTED') ?? failures[0];
  if (failed) {
    const detail = Array.isArray(failed.body) ? failed.body[0] : undefined;
    throw new ApiError(failed.httpStatusCode, detail?.errorCode ?? 'REQUEST_FAILED', failed.referenceId === 'quote' ? detail?.fields : []);
  }
  const result = compositeResponse.find(r => r.referenceId === 'quote')?.body;
  if (!result || Array.isArray(result) || !result.id) throw new ApiError(500, 'REQUEST_FAILED');
  return result;
}

export async function changeSync(opportunity: string, quote: string, syncing: boolean, confirmStart: () => boolean) {
  if (!syncing && !confirmStart()) return false;
  await api(`sobjects/Opportunity/${opportunity}`, 'PATCH', { SyncedQuoteId: syncing ? null : quote });
  return true;
}
