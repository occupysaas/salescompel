import test, { afterEach, type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { computed, nextTick } from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { api, type Description, type Field } from '../src/api.ts';
import { bootstrap, signOut } from '../src/session.ts';
import { FormState } from '../src/records/form-state.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

const leadId = '00Q000000000001AAA';
const accountId = '001000000000001AAA';
const field = (name: string): Field => ({ name, type: 'string', length: 80, nillable: false, createable: true, updateable: true });
const describes: Record<string, Description> = {
  Lead: { name: 'Lead', label: 'Lead', createable: true, updateable: true, fields: [field('LastName'), field('Company')] },
  Account: { name: 'Account', label: 'Account', createable: true, updateable: true, fields: [field('Name')] },
};
interface Seen { url: string; method: string; headers: Headers }
type Reply = (seen: Seen) => Response | undefined | Promise<Response | undefined>;
const checkboxPath = '/services/data/v65.0/candidate/assignmentRules/checkbox';

// A fake server for the session, the metadata reads, the checkbox read and the saves; every request is recorded.
function fakeFetch(seen: Seen[], checkbox: Reply = () => Response.json({ show: true, default: false }), reply?: Reply): typeof fetch {
  return (async (input: string | URL | Request, init?: RequestInit) => {
    const url = decodeURIComponent(String(input));
    if (url.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    if (url.endsWith('/session/logout')) return new Response(null, { status: 204 });
    const request = { url, method: init?.method ?? 'GET', headers: new Headers(init?.headers) };
    seen.push(request);
    const answered = await reply?.(request); if (answered) return answered;
    if (url === checkboxPath) return (await checkbox(request)) ?? Response.json({});
    const object = /\/sobjects\/(\w+)/.exec(url)?.[1] ?? '';
    if (url.endsWith('/describe/layouts')) {
      const fields = describes[object]!.fields.map(f => ({ type: 'Field', value: f.name }));
      return Response.json({ layouts: [{ detailLayoutSections: [], editLayoutSections: [{ heading: 'Edit', columns: 1, layoutRows: [{ layoutItems: [{ layoutComponents: fields }] }] }] }] });
    }
    if (url.endsWith('/describe')) return Response.json(describes[object]);
    if (url.includes('/query')) return Response.json({ records: [] });
    if (request.method === 'POST') return Response.json({ id: object === 'Lead' ? leadId : accountId });
    if (request.method === 'PATCH') return new Response(null, { status: 204 });
    return Response.json(object === 'Lead' ? { Id: leadId, LastName: 'Lovelace', Company: 'Engines' } : { Id: accountId, Name: 'Engines' });
  }) as typeof fetch;
}
async function serve(checkbox?: Reply, reply?: Reply): Promise<Seen[]> {
  const seen: Seen[] = [];
  globalThis.fetch = fakeFetch(seen, checkbox, reply);
  await bootstrap();
  return seen;
}
const autoAssign = (seen: Seen[], method: string) => seen.filter(s => s.method === method).map(s => s.headers.get('Sforce-Auto-Assign'));
const checkboxReads = (seen: Seen[]) => seen.filter(s => s.url === checkboxPath).length;

const fetchBefore = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = fetchBefore; });

test('api() sends Sforce-Auto-Assign: FALSE on every write and none on a read', async () => {
  const seen = await serve(undefined, () => new Response(null, { status: 204 }));
  await api('sobjects/Lead', 'POST', { LastName: 'Lovelace' });
  await api(`sobjects/Lead/${leadId}`, 'PATCH', { Company: 'Engines' });
  await api(`sobjects/Lead/${leadId}`, 'DELETE');
  await api(`sobjects/Lead/${leadId}`);
  assert.deepEqual(seen.map(s => [s.method, s.headers.get('Sforce-Auto-Assign')]), [['POST', 'FALSE'], ['PATCH', 'FALSE'], ['DELETE', 'FALSE'], ['GET', null]]);
});

test('api() sends the caller\'s Sforce-Auto-Assign in any case of the name, and never lets headers replace the token', async () => {
  const seen = await serve(undefined, () => new Response(null, { status: 204 }));
  await api('sobjects/Lead', 'POST', {}, undefined, { 'Sforce-Auto-Assign': 'TRUE' });
  await api('sobjects/Lead', 'POST', {}, undefined, { 'sforce-auto-assign': 'TRUE' });
  await api('sobjects/Lead', 'POST', {}, undefined, { Authorization: 'Bearer other' });
  assert.deepEqual(seen.map(s => s.headers.get('Sforce-Auto-Assign')), ['TRUE', 'TRUE', 'FALSE']);
  assert.deepEqual(seen.map(s => s.headers.get('Authorization')), ['Bearer mock', 'Bearer mock', 'Bearer mock']);
});

test('a write retried after a 401 sends the same headers again', async () => {
  let calls = 0;
  const seen = await serve(undefined, () => ++calls === 1 ? new Response(null, { status: 401 }) : new Response(null, { status: 204 }));
  await api('sobjects/Lead', 'POST', {}, undefined, { 'Sforce-Auto-Assign': 'TRUE' });
  assert.deepEqual(autoAssign(seen, 'POST'), ['TRUE', 'TRUE']);
});

async function openLead(id = ''): Promise<FormState> {
  const state = new FormState();
  await state.open('Lead', id);
  state.values.LastName = 'Lovelace'; state.values.Company = id ? 'Changed' : 'Engines';
  return state;
}

test('a new Lead offers the box unchecked; checked it saves with TRUE, unchecked with FALSE', async () => {
  const seen = await serve();
  let state = await openLead();
  assert.deepEqual(state.assignBox, { show: true, default: false });
  assert.equal(state.assign, false);
  state.assign = true;
  assert.equal(await state.save(), leadId);
  state = await openLead();
  assert.equal(state.assign, false);
  assert.equal(await state.save(), leadId);
  assert.deepEqual(autoAssign(seen, 'POST'), ['TRUE', 'FALSE']);
  assert.equal(checkboxReads(seen), 2);
});

test('a layout default of true starts the box checked', async () => {
  const seen = await serve(() => Response.json({ show: true, default: true }));
  const state = await openLead();
  assert.equal(state.assign, true);
  assert.equal(await state.save(), leadId);
  assert.deepEqual(autoAssign(seen, 'POST'), ['TRUE']);
});

test('a hidden box that defaults on offers nothing and runs the rule on every save', async () => {
  const seen = await serve(() => Response.json({ show: false, default: true }));
  const state = await openLead();
  assert.equal(state.assignBox?.show, false);
  assert.equal(state.assign, false);
  assert.equal(await state.save(), leadId);
  assert.deepEqual(autoAssign(seen, 'POST'), ['TRUE']);
  await signOut();
});

test('a hidden box that defaults off or a failed checkbox read offers nothing, shows no error and saves with FALSE', async () => {
  for (const checkbox of [() => Response.json({ show: false, default: false }), () => Response.json([{ errorCode: 'SERVER_ERROR' }], { status: 500 })]) {
    const seen = await serve(checkbox);
    const state = await openLead();
    assert.equal(state.assignBox?.show ?? false, false);
    assert.equal(state.assign, false);
    assert.equal(state.error, '');
    state.assign = true; // even a stray true is not sent without an offered box
    assert.equal(await state.save(), leadId);
    assert.deepEqual(autoAssign(seen, 'POST'), ['FALSE']);
    await signOut();
  }
});

test('editing a Lead offers the box the same way and sends the choice with the PATCH', async () => {
  const seen = await serve();
  let state = await openLead(leadId);
  assert.deepEqual(state.assignBox, { show: true, default: false });
  state.assign = true;
  assert.equal(await state.save(), leadId);
  state = await openLead(leadId);
  assert.equal(await state.save(), leadId);
  assert.deepEqual(autoAssign(seen, 'PATCH'), ['TRUE', 'FALSE']);
});

test('an Account form reads no checkbox, offers no box and saves with FALSE', async () => {
  const seen = await serve();
  const state = new FormState();
  await state.open('Account');
  state.values.Name = 'Engines';
  assert.equal(state.assignBox, null);
  assert.equal(await state.save(), accountId);
  assert.equal(checkboxReads(seen), 0);
  assert.deepEqual(autoAssign(seen, 'POST'), ['FALSE']);
});

test('a checkbox read that answers after another form opened is dropped', async () => {
  let release!: (r: Response) => void;
  await serve(() => new Promise<Response>(resolve => { release = resolve; }));
  const state = new FormState();
  const first = state.open('Lead');
  while (!release) await new Promise(r => setImmediate(r));
  await state.open('Account');
  release(Response.json({ show: true, default: true })); await first;
  assert.equal(state.object, 'Account');
  assert.equal(state.assignBox, null);
  assert.equal(state.assign, false);
});

// RecordForm as a route modal over the list: real template, router and route-modal host.
async function mountForm(ctx: TestContext, object: string, checkbox?: Reply) {
  const server = await startServer(ctx);
  const seen: Seen[] = [];
  globalThis.fetch = fakeFetch(seen, checkbox);
  const session = await server.ssrLoadModule('/src/session.ts');
  await session.bootstrap();
  ctx.after(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await session.signOut(); });
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const { appRoutes } = await server.ssrLoadModule('/src/app/routes.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as unknown, replaceState(state: unknown) { this.state = state; } } });
  await router.push(`/o/${object}`); await router.push(`/o/${object}/new`);
  // RecordForm guards `beforeunload` on window.
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  const record = router.currentRoute.value.matched.at(-1)!;
  const mounted = await mountSfc('/src/records/RecordForm.vue', { object }, ctx, server, app => { app.use(router); app.provide(matchedRouteKey, computed(() => record)); });
  ctx.after(() => { delete (globalThis as any).window; });
  const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r)); };
  for (let i = 0; i < 200 && !mounted.root.find('form').length; i++) await new Promise(r => setImmediate(r));
  await settle();
  const form = mounted.root.find('form')[0]!;
  const boxes = () => form.findAll(el => el.tag === 'input' && el.props.type === 'checkbox');
  return { ...mounted, seen, form, boxes, settle };
}

test('the Lead form renders a labelled checkbox after the layout sections, and its choice reaches the save', async ctx => {
  const { form, boxes, seen, settle } = await mountForm(ctx, 'Lead');
  const [box] = boxes() as [FakeElement];
  assert.ok(box, 'the Lead form shows the box');
  assert.equal(box.props.checked, false);
  const label = form.find('label').find(l => l.props.for === box.props.id)!;
  assert.ok(box.props.id && label, 'the label is tied to the box by for/id');
  assert.equal(label.text, 'record.assignRule');
  const fieldset = form.find('fieldset')[0]!;
  const parts = fieldset.children.filter(el => !el.tag.startsWith('#'));
  assert.equal(parts.at(-1), box.parent, 'the box comes after the layout sections');
  assert.ok(parts.some(el => el.tag === 'section'));
  box.props.onChange({ target: { checked: true } }); await nextTick();
  assert.equal(boxes()[0]!.props.checked, true);
  await form.props.onSubmit({ preventDefault() {} }); await settle();
  assert.deepEqual(autoAssign(seen, 'POST'), ['TRUE']);
});

test('the Lead form shows no box when the server hides it', async ctx => {
  const { boxes, seen } = await mountForm(ctx, 'Lead', () => Response.json({ show: false, default: false }));
  assert.equal(boxes().length, 0);
  assert.equal(checkboxReads(seen), 1);
});

test('the Account form shows no box and reads no checkbox', async ctx => {
  const { boxes, seen } = await mountForm(ctx, 'Account');
  assert.equal(boxes().length, 0);
  assert.equal(checkboxReads(seen), 0);
});
