import test from 'node:test';
import assert from 'node:assert/strict';
import { renderer } from './home-render.ts';
import { HomeState, type Sources } from '../src/home/home-state.ts';
import { homeQueries, marketingQueries, salesQueries, serviceQueries, todayIn, type HomeContext, type Queries } from '../src/home/home-queries.ts';
import type { CardResult } from '../src/home/home-api.ts';

const today = todayIn('', new Date());
const context: HomeContext = { userId: '005000000000001AAA', scope: 'mine', today };
const everything = ['Opportunity', 'Lead', 'Task', 'Campaign', 'ForecastingItem', 'Contact', 'Account'];
const answers: Record<string, object[]> = {
  currency: [{ DefaultCurrencyIsoCode: 'EUR' }],
  pipeline: [{ n: 37, total: 1200000 }], closing: [{ n: 0, total: null }], won: [{ n: 2, total: 310.5 }], newLeads: [{ n: 48 }],
  byStage: [{ StageName: 'Proposal', n: 2, total: 20 }, { StageName: 'Prospecting', n: 3, total: 10 }],
  stages: [{ MasterLabel: 'Prospecting' }, { MasterLabel: 'Proposal' }],
  wonByMonth: [{ y: Number(today.slice(0, 4)), m: Number(today.slice(5, 7)), n: 1, total: 42 }],
  leadSources: [{ LeadSource: 'Web', n: 4 }, { LeadSource: null, n: 1 }],
  forecast: [{ ForecastingItemCategory: 'ClosedOnly', total: 500 }], quota: [{ total: 900 }],
  deals: [{ Id: '006A', Name: 'Late <deal>', Amount: 5, CloseDate: '2000-01-01', StageName: 'Proposal', Account: { Name: 'Acme' } }, { Id: '006B', Name: 'Next deal', Amount: null, CloseDate: '2999-01-01', StageName: 'Proposal', Account: null }],
  tasks: [{ Id: '00TA', Subject: 'Call back', ActivityDate: '2000-01-01', Priority: 'Normal' }, { Id: '00TB', Subject: null, ActivityDate: today, Priority: 'High' }],
  activeCampaigns: [{ n: 6 }], openLeads: [{ n: 77 }], campaigns: [{ Id: '701A', Name: 'Spring', Status: 'In Progress', NumberOfLeads: 11, NumberOfResponses: 9 }],
  ...Object.fromEntries(Array.from({ length: 8 }, (_, i) => [`week${i}`, [{ n: 8 - i }]])),
};
async function loaded(queries: Queries, { open = everything, refuse = {}, sources = {} }: { open?: string[]; refuse?: Record<string, CardResult>; sources?: Sources } = {}) {
  const s = new HomeState(async sent => Object.fromEntries(Object.keys(sent).map(key => [key, refuse[key] ?? (answers[key] ? { state: 'ok', rows: answers[key]! } : { state: 'hidden' })])), async () => new Set(open));
  await s.load(queries, sources);
  return s;
}
const count = (html: string, what: RegExp) => html.match(what)?.length ?? 0;
const failed: CardResult = { state: 'error', code: 'SERVER_UNAVAILABLE' };

test('home pages', async t => {
  const r = await renderer();
  try {
    const page = (path: string, props: object = {}) => r.render(path, props as Record<string, unknown>);
    await t.test('Sales shows figures, charts, forecast, deals and tasks', async () => {
      const html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context)) });
      assert.match(html, /<h1[^>]*>Sales home/); assert.match(html, /aria-label="Whose records"/); assert.match(html, />Refresh</);
      assert.match(html, /€1,200,000/); assert.match(html, /Deals: 37/); assert.match(html, /€0/); assert.match(html, /No deals/); assert.match(html, /€310\.50/);
      assert.ok(html.indexOf('>Prospecting<') < html.indexOf('>Proposal<'), 'stages follow the sales process');
      assert.equal(count(html, /<figure/g), 2);
      assert.match(html, /My forecast this month/); assert.match(html, /€500/); assert.match(html, /Quota/); assert.match(html, /€900/);
      assert.match(html, /href="\/r\/Opportunity\/006A"[^>]*>.*Late &lt;deal&gt;/); assert.match(html, /Acme/);
      assert.match(html, /href="\/r\/Task\/00TA"/); assert.match(html, /No subject/);
      assert.equal(count(html, />Overdue</g), 2, 'the late deal and the late task');
      assert.doesNotMatch(html, /NaN|null|undefined/);
    });
    await t.test('a single deal shows its own currency', async () => {
      answers.dealsWithCurrency = [{ ...answers.deals![0], CurrencyIsoCode: 'GBP' }];
      try { assert.match(await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context)) }), /£5/); } finally { delete answers.dealsWithCurrency; }
    });
    await t.test('a deal whose currency failed to load is an error, not a deal in the main currency', async () => {
      const html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context), { refuse: { dealsWithCurrency: failed } }) });
      assert.doesNotMatch(html, /Late &lt;deal&gt;/); assert.equal(count(html, /role="alert"/g), 1);
    });
    await t.test('no quota, no quota line; a failed quota is an error, not a missing one', async () => {
      const kept = answers.quota; answers.quota = [{ total: null }];
      try { assert.doesNotMatch(await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context)) }), /Quota/); } finally { answers.quota = kept!; }
      const html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context), { refuse: { quota: failed } }) });
      assert.equal(count(html, /role="alert"/g), 1); assert.doesNotMatch(html, /€500/);
    });
    await t.test('without a known currency totals carry none', async () => {
      const html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context), { refuse: { currency: failed } }) });
      assert.match(html, />1,200,000</); assert.doesNotMatch(html, /[$€]/);
    });
    await t.test('cards the person cannot read are absent, and an empty page says so', async () => {
      let html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context), { open: ['Task'] }) });
      assert.match(html, /My tasks/); assert.equal(count(html, /home-card/g), 1); assert.doesNotMatch(html, /There’s nothing here/);
      const noAmount = Object.fromEntries(Object.keys(salesQueries(context)).filter(k => !['currency', 'stages', 'forecast', 'quota', 'tasks'].includes(k)).map(k => [k, { state: 'hidden' } as CardResult]));
      // The server answers the forecast of such a person with no rows, and quotas follow another permission.
      const forecast = answers.forecast!; answers.forecast = [];
      try {
        html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context), { refuse: noAmount }) });
        assert.equal(count(html, /home-card/g), 1); assert.doesNotMatch(html, /forecast|Quota/i);
      } finally { answers.forecast = forecast; }
      for (const how of [{ open: [] }, { refuse: { ...noAmount, tasks: { state: 'hidden' } as CardResult } }]) {
        html = await page('/src/home/SalesHome.vue', { state: await loaded(salesQueries(context), how) });
        assert.equal(count(html, /home-card/g), 0); assert.match(html, /There’s nothing here that you can see\. The Sales menu/);
      }
    });
    await t.test('Marketing shows its figures, charts, campaigns and list emails', async () => {
      const email = (id: string) => ({ id, createdDate: '2026-12-01T10:00:00.000+0000', object: 'Contact', total: 9, sent: 7, failed: 2 });
      const sources: Sources = { emails: { load: async () => ['a', 'b', 'c', 'd', 'e', 'f'].map(email) } };
      let html = await page('/src/home/MarketingHome.vue', { state: await loaded(marketingQueries(context), { sources }) });
      assert.match(html, /<h1[^>]*>Marketing home/); assert.doesNotMatch(html, /Whose records/);
      assert.match(html, />Latest active campaigns</);
      for (const n of [6, 48, 77]) assert.match(html, new RegExp(`>${n}<`));
      assert.equal(count(html, /<figure/g), 2); assert.match(html, />None</); assert.equal(count(html, /class="plot"/g), 8);
      assert.match(html, /href="\/r\/Campaign\/701A"/); assert.match(html, /Leads: 11 · Responses: 9/);
      assert.equal(count(html, /People: 9 · Sent: 7 · Failed: 2/g), 5); assert.match(html, /href="\/list-emails\/a"/); assert.match(html, /Show all/);
      html = await page('/src/home/MarketingHome.vue', { state: await loaded(marketingQueries(context), { sources: { emails: { load: async () => { throw new Error('x'); } } } }) });
      assert.equal(count(html, /role="alert"/g), 1); assert.equal(count(html, /<figure/g), 2);
      html = await page('/src/home/MarketingHome.vue', { state: await loaded(marketingQueries(context), { sources, refuse: { week3: failed } }) });
      assert.equal(count(html, /<figure/g), 1, 'a missing week is not a zero');
    });
    await t.test('Service shows recent people and tasks, and creates what the person may create', async () => {
      const recent = (type: string, n: number) => Array.from({ length: n }, (_, i) => ({ attributes: { type }, Id: `${type}${i}`, Name: `${type} ${i}` }));
      const sources: Sources = { recent: { objects: ['Contact', 'Account'], load: async () => [...recent('Lead', 3), ...recent('Contact', 7), ...recent('Account', 2)] } };
      const { objects } = await r.load('/src/app/catalog.ts');
      const object = (name: string, createable: boolean) => ({ name, label: name, labelPlural: `${name}s`, queryable: true, createable });
      objects.value = [object('Contact', true), object('Account', false)];
      let html = await page('/src/home/ServiceHome.vue', { state: await loaded(serviceQueries(context), { sources }) });
      assert.match(html, /<h1[^>]*>Service home/); assert.match(html, /href="\/o\/Contact\/new"[^>]*>New contact/); assert.doesNotMatch(html, /New account/);
      assert.equal(count(html, /href="\/r\/Contact\//g), 5); assert.equal(count(html, /href="\/r\/Account\//g), 2); assert.doesNotMatch(html, /\/r\/Lead\//);
      assert.match(html, /Call back/); assert.doesNotMatch(html, /\bcases?\b/i);
      html = await page('/src/home/ServiceHome.vue', { state: await loaded(serviceQueries(context), { sources, open: ['Task'] }) });
      assert.doesNotMatch(html, /Recently viewed/);
    });
    await t.test('Settings lists the objects, and Setup only with access to it', async () => {
      const { setupAllowed } = await r.load('/src/setup/setup-access.ts');
      setupAllowed.value = false;
      let html = await page('/src/home/SettingsHome.vue');
      assert.match(html, /<h1[^>]*>Settings home/); assert.match(html, /href="\/o\/Contact"[^>]*>.*Contacts/); assert.doesNotMatch(html, /href="\/setup/);
      setupAllowed.value = true; html = await page('/src/home/SettingsHome.vue'); setupAllowed.value = false;
      for (const path of ['/setup', '/setup/flows', '/setup/workflow-rules', '/setup/outbound-messages', '/setup/assignment-rules']) assert.match(html, new RegExp(`href="${path}"`));
    });
    await t.test('Home sums up the areas and no longer lists objects', async () => {
      const html = await page('/src/app/Home.vue', { state: await loaded(homeQueries(context), { sources: { recent: { load: async () => [] } } }) });
      for (const title of ['Open pipeline', 'Closing this month', 'New leads this month', 'Won by month', 'New leads by source this month', 'My tasks, due or overdue', 'Items to Approve', 'Recently viewed contacts and accounts']) assert.match(html, new RegExp(title));
      assert.equal(count(html, /<figure/g), 2); assert.match(html, /You haven’t viewed any lately\./); assert.match(html, /Whose records/);
      assert.doesNotMatch(html, /href="\/o\/Contact"/);
    });
  } finally { await r.close(); }
});
