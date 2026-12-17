import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { FormState } from '../src/records/form-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
import type { Description, Field } from '../src/api.ts';

// Plan 64: the new-record form pre-fills default-value formulas from candidate/sobjects/{object}/defaultValues.
const id = '001000000000001AAA';
const field = (name: string, extra: Partial<Field> = {}): Field => ({ name, type: 'string', length: 80, nillable: true, createable: true, updateable: true, ...extra });
const formula = (name: string, extra: Partial<Field> = {}) => field(name, { defaultedOnCreate: true, defaultValueFormula: '"x"', ...extra });
const description: Description = { name: 'Deal__c', fields: [field('Name', { nillable: false }), formula('Region__c'), formula('Score__c', { type: 'double', precision: 18, scale: 0 }),
  formula('Blank__c'), formula('Stage__c', { type: 'picklist', picklistValues: [{ active: true, defaultValue: true, label: 'Open', value: 'Open' }, { active: true, defaultValue: false, label: 'Won', value: 'Won' }] }),
  field('OwnerId', { type: 'reference', nillable: false, defaultedOnCreate: true })] };
const fetchBefore = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = fetchBefore; });

async function setup(defaults: () => Response = () => Response.json({ defaultValues: { Region__c: 'West', Score__c: 5, Stage__c: 'Won' } })) {
  const seen: string[] = []; const posted: Record<string, unknown>[] = [];
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path)); seen.push(`${init?.method ?? 'GET'} ${url}`);
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/defaultValues')) return defaults();
    if (url.endsWith('/describe/layouts')) {
      const section = { heading: 'Edit', columns: 2, layoutRows: [{ layoutItems: [{ layoutComponents: ['Name', 'Region__c', 'Score__c', 'Blank__c', 'Stage__c', 'OwnerId'].map(value => ({ type: 'Field', value })) }] }] };
      return Response.json({ layouts: [{ detailLayoutSections: [section], editLayoutSections: [section] }] });
    }
    if (url.endsWith('/describe')) return Response.json(description);
    if (url.includes('FROM Organization')) return Response.json({ records: [{ DefaultCurrencyIsoCode: 'USD' }] });
    if (url.includes('/query')) return Response.json({ records: [] });
    if (init?.method === 'POST' || init?.method === 'PATCH') { posted.push(JSON.parse(String(init.body))); return init.method === 'POST' ? Response.json({ id }) : new Response(null, { status: 204 }); }
    return Response.json({ Id: id, Name: 'Deal', Region__c: 'North', Score__c: 1, Blank__c: null, Stage__c: 'Open' });
  };
  await bootstrap(); return { seen, posted };
}

test('a new record pre-fills default-value formulas; the form is not dirty', async () => {
  const { seen } = await setup();
  const state = new FormState(); await state.open('Deal__c');
  assert.ok(seen.includes('GET /services/data/v65.0/candidate/sobjects/Deal__c/defaultValues'));
  assert.deepEqual([state.values.Region__c, state.values.Score__c, state.values.Blank__c, state.values.Stage__c], ['West', '5', '', 'Won']);
  assert.equal(state.dirty, false);
});

test('a cleared pre-filled default saves null; an empty field without a default stays omitted', async () => {
  const { posted } = await setup();
  const state = new FormState(); await state.open('Deal__c');
  state.input('Name', 'Deal'); state.input('Region__c', '');
  assert.equal(await state.save(), id);
  assert.deepEqual(posted[0], { Name: 'Deal', Region__c: null, Score__c: 5, Stage__c: 'Won' });
});

test('an action default and a parent prefill win over a default formula', async () => {
  await setup();
  const state = new FormState(); await state.open('Deal__c', '', '', { Region__c: 'East' });
  assert.equal(state.values.Region__c, 'East'); assert.equal(state.values.Score__c, '5');
});

test('without the endpoint the form still opens and leaves the defaults to the server', async () => {
  const { posted } = await setup(() => Response.json([{ errorCode: 'UNKNOWN_EXCEPTION', message: 'x' }], { status: 500 }));
  const state = new FormState(); await state.open('Deal__c');
  assert.equal(state.error, ''); assert.equal(state.values.Region__c, ''); assert.equal(state.values.Stage__c, 'Open');
  state.input('Name', 'Deal');
  assert.equal(await state.save(), id);
  assert.deepEqual(posted[0], { Name: 'Deal', Stage__c: 'Open' });
});

test('edit never calls defaultValues and keeps the record values', async () => {
  const { seen, posted } = await setup();
  const state = new FormState(); await state.open('Deal__c', id);
  assert.equal(seen.some(s => s.includes('defaultValues')), false);
  assert.equal(state.values.Region__c, 'North');
  state.input('Region__c', ''); assert.equal(await state.save(), id);
  assert.deepEqual(posted[0], { Region__c: null });
});
