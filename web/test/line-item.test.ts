import test, { afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { reactive } from 'vue';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import type { Field } from '../src/api.ts';
const opportunity = '006000000000001AAA', other = '006000000000002AAA', book = '01s000000000001AAA', otherBook = '01s000000000002AAA';
const entryA = '01u000000000001AAA', entryB = '01u000000000002AAA', line = '00k000000000001AAA';
const field = (name: string, type = 'string', extra: Partial<Field> = {}): Field => ({ name, type, length: 255, nillable: true, createable: true, updateable: true, ...extra });
const money = { precision: 18, scale: 2 }, readOnly = { createable: false, updateable: false };
const lineFields = () => [
  field('OpportunityId', 'reference', { referenceTo: ['Opportunity'], nillable: false, updateable: false }),
  field('PricebookEntryId', 'reference', { referenceTo: ['PricebookEntry'], nillable: false, updateable: false }),
  field('Quantity', 'double', { precision: 12, scale: 2, nillable: false }), field('UnitPrice', 'currency', money),
  field('TotalPrice', 'currency', money), field('ListPrice', 'currency', { ...money, ...readOnly }), field('Discount', 'percent', { precision: 5, scale: 2 }),
];
const stored = { Id: line, OpportunityId: opportunity, PricebookEntryId: entryA, Quantity: 2, UnitPrice: 10, TotalPrice: 20, ListPrice: 10, Discount: null };
const fetchBefore = globalThis.fetch;
afterEach(async () => { await signOut(); globalThis.fetch = fetchBefore; });
interface Options { fields?: Field[]; entryFields?: string[]; hiddenBook?: boolean; bookOf?: Record<string, string | null>; record?: Record<string, unknown>; object?: string; refuse?: boolean; hold?: (q: string) => Promise<void> | undefined }
async function setup(o: Options = {}) {
  const queries: string[] = [], bodies: string[] = [];
  const fields = o.fields ?? lineFields();
  const books = o.bookOf ?? { [opportunity]: book, [other]: otherBook };
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (url.includes('/sobjects/') && (init?.method === 'POST' || init?.method === 'PATCH')) {
      bodies.push(String(init.body));
      if (o.refuse) return Response.json([{ errorCode: 'FIELD_INTEGRITY_EXCEPTION', fields: ['UnitPrice'] }], { status: 400 });
      return init.method === 'POST' ? Response.json({ id: line }, { status: 201 }) : new Response(null, { status: 204 });
    }
    if (url.endsWith('/describe/layouts')) return Response.json({ layouts: [{ detailLayoutSections: [{ columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: fields.map(f => ({ type: 'Field', value: f.name })) }] }] }] }] });
    if (url.endsWith('/PricebookEntry/describe')) return Response.json({ name: 'PricebookEntry', fields: (o.entryFields ?? ['Id', 'Name', 'ProductCode', 'UnitPrice']).map(name => field(name)) });
    if ((url.endsWith('/Opportunity/describe') || url.endsWith('/Quote/describe')) && o.object !== 'Opportunity') return Response.json({ name: url.endsWith('/Quote/describe') ? 'Quote' : 'Opportunity', fields: o.hiddenBook ? [field('Name')] : [field('Name'), field('Pricebook2Id')] });
    if (url.endsWith('/describe')) return Response.json({ name: o.object ?? 'OpportunityLineItem', fields });
    const q = /\/query\?q=(.*)$/.exec(url)?.[1];
    if (q) {
      queries.push(q);
      await o.hold?.(q);
      if (q.includes('FROM Opportunity ') || q.includes('FROM Quote WHERE')) {
        if (o.hiddenBook && q.includes('Pricebook2Id')) return Response.json([{ errorCode: 'INVALID_FIELD' }], { status: 400 });
        if (o.hiddenBook) return Response.json({ records: [{ Id: opportunity }] });
        const id = /Id = '(\w+)'/.exec(q)![1]!;
        return Response.json({ records: id in books ? [{ Pricebook2Id: books[id] }] : [] });
      }
      if (q.includes('FROM PricebookEntry')) return new Response(`{"records":[{"Id":"${entryA}","Name":"Desk","ProductCode":"D-1","UnitPrice":10.5,"Pricebook2":{"Name":"Standard"}},{"Id":"${entryB}","Name":"Lamp","ProductCode":null,"UnitPrice":1234567890123456.79,"Pricebook2":{"Name":"Partner"}}]}`);
      return Response.json({ records: [] });
    }
    return Response.json(o.record ?? stored);
  };
  await bootstrap();
  return { queries, bodies, entryQueries: () => queries.filter(q => q.includes('FROM PricebookEntry')) };
}
const open = async (id = '', parent = id ? '' : `OpportunityId:${opportunity}`, object = 'OpportunityLineItem') => {
  const state = reactive(new FormState()); await state.open(object, id, parent); assert.equal(state.error, ''); return state;
};
const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(r => setImmediate(r)); };

test('a new line offers only active entries of the opportunity price book', async () => {
  const { entryQueries } = await setup(); const state = await open();
  assert.deepEqual(entryQueries(), [`SELECT Id,Name,Pricebook2.Name,ProductCode,UnitPrice FROM PricebookEntry WHERE IsActive = true AND Pricebook2.IsActive = true AND Pricebook2Id = '${book}' ORDER BY Name, Id LIMIT 200`]);
  assert.deepEqual(state.lookupOptions.PricebookEntryId, [{ id: entryA, name: 'Desk · D-1', price: '10.5' }, { id: entryB, name: 'Lamp', price: '1234567890123456.79' }]);
});
test('without a price book every active entry is offered with its price book; unreadable fields are not queried', async () => {
  const { entryQueries } = await setup({ bookOf: { [opportunity]: null }, entryFields: ['Id', 'Name'] }); const state = await open();
  assert.deepEqual(entryQueries(), ['SELECT Id,Name,Pricebook2.Name FROM PricebookEntry WHERE IsActive = true AND Pricebook2.IsActive = true ORDER BY Name, Id LIMIT 200']);
  assert.equal(state.lookupOptions.PricebookEntryId![1]!.name, 'Lamp · Partner');
});
test('a caller who cannot read the price book of the opportunity is offered every active entry', async () => {
  const { entryQueries } = await setup({ hiddenBook: true }); const state = await open();
  assert.equal(entryQueries().length, 1); assert.ok(!entryQueries()[0]!.includes('Pricebook2Id ='));
  assert.equal(state.lookupOptions.PricebookEntryId!.length, 2);
});
test('another opportunity empties the entry and its filled price, but keeps an entered price', async () => {
  await setup(); const state = await open();
  state.input('PricebookEntryId', entryA); state.input('OpportunityId', other);
  assert.equal(state.values.PricebookEntryId, ''); assert.equal(state.values.UnitPrice, '');
  await settle(); state.input('PricebookEntryId', entryB); assert.equal(state.values.UnitPrice, '1234567890123456.79');
  state.input('UnitPrice', '9'); state.input('OpportunityId', opportunity);
  assert.equal(state.values.PricebookEntryId, ''); assert.equal(state.values.UnitPrice, '9');
});
test('entries follow the entered opportunity; a late answer for an earlier one is dropped', async () => {
  let release!: () => void;
  const held = new Promise<void>(r => { release = r; });
  const { entryQueries } = await setup({ hold: q => q.includes(`Id = '${opportunity}'`) ? held : undefined });
  const state = await open('', '');
  assert.deepEqual(state.lookupOptions.PricebookEntryId, []); assert.deepEqual(entryQueries(), []);
  state.input('OpportunityId', opportunity); state.input('OpportunityId', other); await settle();
  assert.equal(entryQueries().length, 1); assert.ok(entryQueries()[0]!.includes(otherBook)); assert.equal(state.lookupOptions.PricebookEntryId!.length, 2);
  state.input('OpportunityId', 'not-an-id'); await settle();
  assert.deepEqual(state.lookupOptions.PricebookEntryId, []);
  release(); await settle();
  assert.deepEqual(state.lookupOptions.PricebookEntryId, []);
});
test('an entry fills in its exact list price, and only the sales price is sent', async () => {
  const { bodies } = await setup(); const state = await open();
  state.input('PricebookEntryId', entryA); assert.equal(state.values.UnitPrice, '10.5');
  state.input('PricebookEntryId', ''); assert.equal(state.values.UnitPrice, '');
  state.input('PricebookEntryId', entryB); state.input('Quantity', '2');
  assert.equal(await state.save(), line);
  assert.equal(bodies[0], `{"OpportunityId":"${opportunity}","PricebookEntryId":"${entryB}","Quantity":2,"Discount":null,"UnitPrice":1234567890123456.79}`);
});
test('an entered price survives another entry, and the last entered price is the one sent', async () => {
  const { bodies } = await setup(); const state = await open();
  state.input('PricebookEntryId', entryA); state.input('UnitPrice', '9'); state.input('PricebookEntryId', entryB);
  assert.equal(state.values.UnitPrice, '9');
  state.input('TotalPrice', '15.00'); assert.equal(state.values.UnitPrice, '');
  state.input('PricebookEntryId', entryA); assert.equal(state.values.UnitPrice, '');
  state.input('Quantity', '1'); await state.save();
  assert.equal(bodies[0], `{"OpportunityId":"${opportunity}","PricebookEntryId":"${entryA}","Quantity":1,"Discount":null,"TotalPrice":15.00}`);
});
for (const [title, inputs, want] of [
  ['a new quantity sends the shown sales price', { Quantity: '3' }, '{"Quantity":3,"UnitPrice":10}'],
  ['a new discount sends the shown sales price', { Discount: '5' }, '{"Discount":5,"UnitPrice":10}'],
  ['a new quantity and discount send the shown sales price', { Quantity: '3', Discount: '5' }, '{"Quantity":3,"Discount":5,"UnitPrice":10}'],
  ['an entered total goes without the sales price', { Quantity: '3', TotalPrice: '24' }, '{"Quantity":3,"TotalPrice":24}'],
  ['an entered sales price goes without the total', { UnitPrice: '12' }, '{"UnitPrice":12}'],
  ['a total entered and replaced by the old sales price sends that price', { TotalPrice: '24', UnitPrice: '10' }, '{"UnitPrice":10}'],
  ['an emptied sales price leaves the shown total to decide', { UnitPrice: '' }, '{"TotalPrice":20}'],
  ['both prices emptied are sent as null', { UnitPrice: '', TotalPrice: '' }, '{"UnitPrice":null,"TotalPrice":null}'],
] as const) test(`edit: ${title}`, async () => {
  const { bodies } = await setup(); const state = await open(line);
  for (const [name, value] of Object.entries(inputs)) state.input(name, value);
  assert.equal(await state.save(), line); assert.deepEqual(bodies, [want]);
});
test('a sales price that the caller cannot edit is never sent', async () => {
  const { bodies } = await setup({ fields: lineFields().map(f => f.name === 'UnitPrice' ? { ...f, ...readOnly } : f) });
  const state = await open(line); state.input('Quantity', '3'); await state.save();
  assert.deepEqual(bodies, ['{"Quantity":3}']);
});
test('a refused line keeps its draft and shows the error at the price', async () => {
  await setup({ refuse: true }); const state = await open(line); state.input('UnitPrice', '-1');
  assert.equal(await state.save(), null); assert.deepEqual(state.fieldErrors, { UnitPrice: 'FIELD_INTEGRITY_EXCEPTION' });
  assert.equal(state.values.UnitPrice, '-1'); assert.equal(state.dirty, true);
});
for (const lines of [true, false]) test(`Amount is ${lines ? 'read-only' : 'editable'} ${lines ? 'with' : 'without'} line items`, async () => {
  const { bodies } = await setup({ object: 'Opportunity', fields: [field('Name'), field('Amount', 'currency', money)], record: { Id: opportunity, Name: 'Deal', Amount: 20, HasOpportunityLineItem: lines } });
  const state = await open(opportunity, '', 'Opportunity');
  assert.equal(state.writable(state.fields.find(f => f.name === 'Amount')!), !lines);
  state.input('Name', 'Renamed'); state.input('Amount', '5'); await state.save();
  assert.deepEqual(bodies, [lines ? '{"Name":"Renamed"}' : '{"Name":"Renamed","Amount":5}']);
});
for (const priceBook of [book, null]) test(`quote product choices with price book ${priceBook}`, async () => {
  const quote = '0Q0000000000001AAA';
  const fields = lineFields().map(f => f.name === 'OpportunityId' ? { ...f, name: 'QuoteId', referenceTo: ['Quote'] }
    : f.name === 'TotalPrice' ? { ...f, ...readOnly } : f);
  const { queries, entryQueries, bodies } = await setup({ object: 'QuoteLineItem', fields, bookOf: { [quote]: priceBook } });
  const state = await open('', `QuoteId:${quote}`, 'QuoteLineItem');
  assert.ok(queries.includes(`SELECT Pricebook2Id FROM Quote WHERE Id = '${quote}'`));
  if (!priceBook) { assert.deepEqual(state.lookupOptions.PricebookEntryId, []); return; }
  assert.match(entryQueries()[0]!, new RegExp(`IsActive = true AND Pricebook2.IsActive = true AND Pricebook2Id = '${book}'`));
  state.input('PricebookEntryId', entryA);
  assert.equal(state.values.UnitPrice, '10.5');
  state.input('Quantity', '2');
  assert.equal(await state.save(), line);
  assert.deepEqual(JSON.parse(bodies[0]!), { QuoteId: quote, PricebookEntryId: entryA, Quantity: 2, UnitPrice: 10.5, Discount: null });
  state.input('QuoteId', '');
  assert.equal(state.values.PricebookEntryId, '');
  assert.equal(state.values.UnitPrice, '');
  assert.deepEqual(state.lookupOptions.PricebookEntryId, []);
  await settle();
});
