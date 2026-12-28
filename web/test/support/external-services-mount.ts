// Mounts the External Services pages against a fake request seam (no network), as credentials-setup.test.ts does
// for Named Credentials, with the fixtures and the helpers the External Services tests share.
import type { TestContext } from 'node:test';
import assert from 'node:assert/strict';
import * as Vue from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../../src/app/routes.ts';
import { mountSfc, startServer, type FakeElement } from './sfc-renderer.ts';
import type { ServiceDetail, ServiceInference, ServiceSummary, ServiceValidation } from '../../src/setup/external-services-api.ts';

export const page = '/setup/external-services';
export const label = (el: FakeElement): string => el.text || el.children.map(label).join('');
export const button = (root: FakeElement, name: string) => root.find('button').find(b => label(b) === name)!;
export const title = (d: FakeElement) => label(d.find('h2')[0]!);
const titled = (d: FakeElement, key: string) => title(d) === key || title(d).startsWith(`${key} `);
export const openDialog = (root: FakeElement, key: string) => root.find('dialog').find(d => d.open && titled(d, key));
export const flush = async () => { for (let i = 0; i < 12; i++) await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
export const field = (d: FakeElement, suffix: string) =>
  d.findAll(el => ['input', 'select', 'textarea'].includes(el.tag) && String(el.props.id ?? '').endsWith(suffix))[0]!;
export const type = async (el: FakeElement, value: string) => { el.props.onInput({ target: { value } }); await flush(); };
export const choose = async (el: FakeElement, value: string) => { el.props.onChange({ target: { value } }); await flush(); };
export const submit = async (d: FakeElement) => { await d.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); };
export const click = async (el: FakeElement) => { await el.props.onClick({ preventDefault() {}, button: 0 }); await flush(); };
export const escape = async (d: FakeElement) => { await d.props.onCancel({ preventDefault() {} }); await flush(); };
export const alerts = (d: FakeElement) => d.findAll(el => el.props.role === 'alert').map(label);
export const marked = (root: FakeElement, attr: string) => root.findAll(el => el.props[attr] !== undefined);
export const footer = (d: FakeElement, name: string) => button(d.find('footer')[0]!, name);

export const summary = (name: string, over: Partial<ServiceSummary> = {}): ServiceSummary => ({
  name, label: `${name} label`, description: '', namedCredential: 'Billing', status: 'Complete', providerType: 'Custom', systemVersion: 9,
  sourceVersion: '3.0.3', sourceFormat: 'yaml', operations: 2, activeOperations: 1, ...over,
});
export const detail = (over: Partial<ServiceDetail> = {}): ServiceDetail => ({
  name: 'Pets', label: 'Pet store', description: '', namedCredential: 'Billing', status: 'Complete', providerType: 'Custom', systemVersion: 9,
  sourceVersion: '3.0.3', sourceFormat: 'yaml', activeOperations: 1, serviceBinding: null, revision: 2,
  operations: [
    { name: 'listPets', label: 'listPets', method: 'GET', path: '/pets', active: true, inputs: [{ name: 'limit', flowName: 'limit', in: 'query', type: 'Integer', required: false }],
      outputs: [{ name: '2XX', type: 'ExternalService__Pets_listPets_OUT_2XX' }] },
    { name: 'addPet', label: 'addPet', method: 'POST', path: '/pets', active: false, inputs: [], outputs: [] },
  ],
  types: [{ name: 'ExternalService__Pets_Pet', fields: [{ name: 'id', flowName: 'id', type: 'Integer', required: true }], mapType: null }],
  notes: [{ code: 'renamed', pointer: '/components/schemas/Pet', text: 'a property was renamed for flows' }],
  warnings: [{ code: 'header-ignored', pointer: '/paths/~1pets/get/parameters/0', text: 'a reserved header parameter is ignored' }],
  ...over,
});
export const validation = (over: Partial<ServiceValidation> = {}): ServiceValidation => ({
  valid: true, sourceVersion: '3.0.3', sourceFormat: 'yaml', errors: [], warnings: [], notes: [], mediaTypes: [], operations: detail().operations, ...over,
});

type File = 'ExternalServices' | 'ExternalServiceDetail' | 'ExternalServiceEditor' | 'HttpCalloutEditor';
export interface Options {
  list?: ServiceSummary[]; details?: ServiceDetail[];
  refuse?: (call: string, ApiError: any) => unknown;
  /** The answer of the n-th validate (from 0). */
  validate?: (body: any, n: number) => ServiceValidation;
  infer?: (body: any) => ServiceInference;
}
// Mounts a page or an editor after navigating through paths, as the app would.
export async function mountAt(ctx: TestContext, file: File, paths: string[], options: Options = {}) {
  const server = await startServer(ctx);
  const { externalServicesApi } = await server.ssrLoadModule('/src/setup/external-services-api.ts');
  const { ApiError } = await server.ssrLoadModule('/src/api.ts');
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const list = structuredClone(options.list ?? [summary('Pets')]), details = structuredClone(options.details ?? [detail()]);
  const calls: { call: string; body?: any }[] = [];
  let validations = 0;
  const request = async (path: string, method = 'GET', data?: any) => {
    const call = `${method} ${path}`;
    calls.push({ call, ...(data === undefined ? {} : { body: structuredClone(data) }) });
    const refusal = options.refuse?.(call, ApiError);
    if (refusal) throw refusal;
    if (path === 'candidate/namedCredentials') return [{ name: 'Billing' }, { name: 'Weather' }];
    const rest = /^candidate\/externalServices(?:\/(.*))?$/.exec(path)![1];
    if (!rest) return structuredClone(method === 'GET' ? list : detail({ name: data.name }));
    if (rest === 'validate') return structuredClone(options.validate?.(data, validations++) ?? validation());
    if (rest === 'httpCallout/infer') return structuredClone(options.infer!(data));
    const name = decodeURIComponent(rest);
    const row = details.find(d => d.name === name);
    if (!row) throw new ApiError(404, 'NOT_FOUND');
    if (method === 'DELETE') {
      details.splice(details.indexOf(row), 1);
      list.splice(list.findIndex(s => s.name === name), 1);
      return undefined;
    }
    if (method === 'PATCH' && data.operations) for (const o of row.operations) o.active = !!data.operations.find((x: any) => x.name === o.name)?.active;
    return structuredClone(row);
  };
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as Record<string, unknown>, replaceState(state: Record<string, unknown>) { this.state = state; } } });
  for (const path of paths) await router.push(path);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  // Stands in for the RouterView, so the leave guards register on this route's record.
  const current = router.currentRoute.value, record = current.matched.at(-1)!;
  const props = { api: externalServicesApi(request, async () => new Blob(['{}'])), ...(file === 'ExternalServices' ? {} : current.params) };
  const shell = await mountSfc(`/src/setup/${file}.vue`, props, ctx, server, app => { app.use(router); app.provide(matchedRouteKey, Vue.computed(() => record)); });
  // One mount per test: a second mount's hooks would run after this one removed window and document.
  ctx.after(() => { delete (globalThis as any).window; });
  await flush();
  const editor = shell.root.find('dialog')[0]!;
  return {
    ...shell, calls, router, editor, flush,
    link: (name: string) => shell.root.find('a').find(a => label(a) === name)!,
    path: () => router.currentRoute.value.fullPath,
    writes: () => calls.filter(c => !c.call.startsWith('GET') && !c.call.endsWith('/validate') && !c.call.endsWith('/infer')),
  };
}

/** Every field has an id and exactly one label for it, and every button has a name. */
export function assertLabelled(root: FakeElement, least: number) {
  const fields = root.findAll(el => ['input', 'select', 'textarea'].includes(el.tag));
  assert.ok(fields.length >= least, `saw ${fields.length}`);
  for (const el of fields) {
    assert.ok(el.props.id, `${el.tag} ${el.props.type ?? ''} has an id`);
    assert.equal(root.findAll(l => l.tag === 'label' && l.props.for === el.props.id).length, 1, `label for ${el.props.id}`);
  }
  for (const b of root.find('button')) assert.ok(label(b).trim() || b.props['aria-label'], 'a button has a name');
}
