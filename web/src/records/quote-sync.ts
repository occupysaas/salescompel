import { api, ApiError, duplicateWarning, type RecordData } from '../api.ts';
import { recordId } from './layout.ts';
import { queryLocator } from './query-locator.ts';

const copiedFields = ['PricebookEntryId', 'Quantity', 'UnitPrice', 'Discount', 'Description', 'ServiceDate', 'SortOrder'];
interface Subresponse {
  referenceId: string;
  httpStatusCode: number;
  body: { id: string } | SubError[];
}
// A failed subrequest answers [{errorCode, fields}]; a failed Collections subrequest answers one
// {success, errors: [{statusCode, fields}]} per record, with ALL_OR_NONE_OPERATION_ROLLED_BACK for the untouched ones.
interface SubError { errorCode?: string; fields?: string[]; duplicateResult?: unknown; errors?: { statusCode?: string; fields?: string[] }[] }
const echoes = ['PROCESSING_HALTED', 'ALL_OR_NONE_OPERATION_ROLLED_BACK'];
function realError(body: Subresponse['body']): { code: string; fields?: string[] } | undefined {
  if (!Array.isArray(body)) return undefined;
  const found = body.flatMap(item => item.errors?.map(e => ({ code: e.statusCode, fields: e.fields }))
    ?? [{ code: item.errorCode, fields: item.fields }]);
  const real = found.find(e => e.code && !echoes.includes(e.code)) ?? found.find(e => e.code);
  return real?.code ? { code: real.code, fields: real.fields } : undefined;
}
/** Creates a quote with the opportunity's lines. `headers` apply to every save of the request. */
export async function createQuote(data: RecordData, headers?: Record<string, string>): Promise<{ id: string }> {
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
  }, undefined, headers);
  const failures = compositeResponse.filter(r => r.httpStatusCode >= 400);
  const failed = failures.find(r => { const code = realError(r.body)?.code; return code && !echoes.includes(code); }) ?? failures[0];
  if (failed) {
    const detail = realError(failed.body);
    const error = new ApiError(failed.httpStatusCode, detail?.code ?? 'REQUEST_FAILED', failed.referenceId === 'quote' ? detail?.fields : []);
    if (detail?.code === 'DUPLICATES_DETECTED' && Array.isArray(failed.body)) error.duplicates = duplicateWarning(failed.body[0]?.duplicateResult);
    throw error;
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
