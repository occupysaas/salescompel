// Form rules for opportunity and quote products.
// The server owns the price rules; the form only sends what they need.
import { api, type Field, type RecordData } from '../api.ts';
import { describe } from './metadata.ts';
import { recordId } from './layout.ts';
import { toApiValue, type ControlValue } from './fields.ts';
export interface LookupOption { id: string; name: string; price?: string }
type Values = Record<string, ControlValue>;
export const isLineItem = (object: string): boolean => object === 'OpportunityLineItem' || object === 'QuoteLineItem';
/** The server ignores an Amount sent while the opportunity has products. */
export const amountFromLines = (object: string, record: RecordData): boolean =>
  object === 'Opportunity' && record.HasOpportunityLineItem === true;
const blank = (value: ControlValue | undefined): boolean => String(value ?? '').trim() === '';

/** Quotes require a known price book. Opportunities without one offer entries from all active books. */
export async function entryOptions(parentId: ControlValue | undefined, object: 'Quote' | 'Opportunity'): Promise<LookupOption[]> {
  if (typeof parentId !== 'string' || !recordId.test(parentId)) return [];
  const run = (q: string) => api<{ records: RecordData[] }>(`query?q=${encodeURIComponent(q)}`);
  // A query that names a field the caller can't read fails as a whole.
  const hasBook = (await describe(object)).fields.some(f => f.name === 'Pricebook2Id');
  const parent = (await run(`SELECT ${hasBook ? 'Pricebook2Id' : 'Id'} FROM ${object} WHERE Id = '${parentId}'`)).records[0];
  if (!parent) return [];
  const book = parent.Pricebook2Id ? String(parent.Pricebook2Id) : '';
  if (object === 'Quote' && !book) return [];
  if (book && !recordId.test(book)) return [];
  const readable = new Set((await describe('PricebookEntry')).fields.map(f => f.name));
  const columns = ['Id', 'Name', 'Pricebook2.Name', ...['ProductCode', 'UnitPrice'].filter(name => readable.has(name))];
  const { records } = await run(`SELECT ${columns.join(',')} FROM PricebookEntry WHERE IsActive = true AND Pricebook2.IsActive = true${book ? ` AND Pricebook2Id = '${book}'` : ''} ORDER BY Name, Id LIMIT 200`);
  return records.map(r => ({
    id: String(r.Id),
    name: [r.Name, r.ProductCode, book ? '' : (r.Pricebook2 as RecordData | null)?.Name].filter(Boolean).join(' · '),
    price: r.UnitPrice === null || r.UnitPrice === undefined ? '' : String(r.UnitPrice),
  }));
}

/** Applies one input. Another opportunity empties the entry. A chosen entry
 * fills in its list price unless another price was entered. Entering one price
 * empties the other, which the server then computes. */
export function lineItemInput(values: Values, name: string, value: ControlValue, options: LookupOption[]): void {
  const price = (id: ControlValue | undefined) => options.find(o => o.id === id)?.price ?? '';
  if ((name === 'QuoteId' || name === 'OpportunityId') && !blank(values.PricebookEntryId)) lineItemInput(values, 'PricebookEntryId', '', options);
  if (name === 'PricebookEntryId' && blank(values.TotalPrice) && String(values.UnitPrice ?? '') === price(values[name])) values.UnitPrice = price(value);
  if (name === 'UnitPrice' && !blank(value)) values.TotalPrice = '';
  if (name === 'TotalPrice' && !blank(value)) values.UnitPrice = '';
  values[name] = value;
}

/** Leaves only the entered price in the request. A new quantity or discount goes
 * with the shown sales price, so the saved line has the price the form showed. */
export function lineItemPrices(data: RecordData, writable: Field[], values: Values, changed: Set<string>): void {
  const prices = writable.filter(f => f.name === 'UnitPrice' || f.name === 'TotalPrice');
  const entered = prices.filter(f => !blank(values[f.name]));
  if (prices.some(f => f.name in data)) {
    if (entered.length !== 1) return;
    for (const f of prices) delete data[f.name];
    data[entered[0]!.name] = toApiValue(entered[0]!, values[entered[0]!.name]!);
    return;
  }
  const unit = entered.find(f => f.name === 'UnitPrice');
  if (unit && (changed.has('Quantity') || changed.has('Discount'))) data.UnitPrice = toApiValue(unit, values.UnitPrice!);
}
