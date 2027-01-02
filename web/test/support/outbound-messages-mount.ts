// Mounts the Outbound messages pages against a fake request seam (no network), with the real English catalog, so a test
// reads what a person reads. The fixtures are shared with the tests that mount nothing.
import type { TestContext } from 'node:test';
import { readFile } from 'node:fs/promises';
import * as Vue from 'vue';
import { createRouter, createMemoryHistory } from 'vue-router';
import { appRoutes } from '../../src/app/routes.ts';
import { mountSfc, startServer, type FakeElement } from './sfc-renderer.ts';
import type { OutboundDelivery, OutboundDeliveryPage, OutboundMessageDetail } from '../../src/setup/outbound-messages-api.ts';

export const page = '/setup/outbound-messages';
export const id = '04k000000000001AAA', endpoint = 'https://listener.example.com/hook?token=abc';
export const message = (over: Partial<OutboundMessageDetail> = {}): OutboundMessageDetail => ({
  id, object: 'Lead', name: 'Notify', label: 'Notify the listener', endpoint, user: 'sender@example.com', sending: false, runs: true,
  waiting: 0, failed: 0, description: 'Tells the listener', apiVersion: '65.0', fields: ['Company', 'LastName'], includeSessionId: true,
  useDeadLetterQueue: false, protected: false, problems: [], rules: [], flows: [], ...over,
});
export const delivery = (name: string, over: Partial<OutboundDelivery> = {}): OutboundDelivery => ({
  id: name, messageId: id, object: 'Lead', message: 'Notify', recordId: '00Q000000000001AAA', state: 'pending', attempts: 2,
  dueAt: '2026-12-30T10:00:00Z', expiresAt: '2026-12-31T08:00:00Z', createdAt: '2026-12-30T08:00:00Z', updatedAt: '2026-12-30T09:00:00Z',
  lastError: '', lastStatus: 0, ...over,
});

export const label = (el: FakeElement): string => (el.text || el.children.map(label).join('')).replace(/[\u2068\u2069]/g, '');
export const words = (el: FakeElement): string => label(el).replace(/\s+/g, ' ').trim();
export const button = (root: FakeElement, name: string) => root.find('button').find(b => words(b) === name)!;
export const openDialog = (root: FakeElement, title: string) => root.find('dialog').find(d => d.open && words(d.find('h2')[0]!).startsWith(title));
export const flush = async () => { for (let i = 0; i < 12; i++) await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
export const click = async (el: FakeElement) => { await el.props.onClick({ preventDefault() {}, button: 0 }); await flush(); };
export const alerts = (root: FakeElement) => root.findAll(el => el.props.role === 'alert').map(words);
export const marked = (root: FakeElement, attr: string, value?: string) => root.findAll(el => value === undefined ? el.props[attr] !== undefined : el.props[attr] === value);
export const cells = (row: FakeElement) => row.findAll(el => el.tag === 'th' || el.tag === 'td').map(words);
export const switches = (root: FakeElement) => root.findAll(el => el.props.role === 'switch');
export const when = (value: string) => new Intl.DateTimeFormat('en-US', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value)).replace(/\s+/g, ' ');
/** Clicks a switch to wanted and answers what the box shows right after, before any answer of the server. */
export async function flip(el: FakeElement, wanted: boolean): Promise<boolean> {
  const box = { checked: wanted };
  el.props.onChange({ target: box });
  const shown = box.checked;
  await flush();
  return shown;
}

type File = 'OutboundMessages' | 'OutboundMessageDetail';
export interface Options {
  messages?: OutboundMessageDetail[]; deliveries?: OutboundDelivery[];
  /** An error to answer a call with; it may keep the answer waiting. */
  refuse?: (call: string, ApiError: any) => unknown;
  /** The pages of the deliveries, in place of the rows of deliveries. */
  pages?: (state: string, before: string) => OutboundDeliveryPage;
}
/** Mounts a file at the last of paths. messages and deliveries are what the server holds: a test may change them. */
export async function mountAt(ctx: TestContext, file: File, paths: string[], options: Options = {}) {
  const server = await startServer(ctx);
  const { outboundMessagesApi } = await server.ssrLoadModule('/src/setup/outbound-messages-api.ts');
  const { ApiError } = await server.ssrLoadModule('/src/api.ts');
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../../locales/messages/en_US.json', import.meta.url), 'utf8')));
  const messages = structuredClone(options.messages ?? [message()]), deliveries = structuredClone(options.deliveries ?? []);
  const count = (m: OutboundMessageDetail) => {
    const own = deliveries.filter(d => d.messageId === m.id), failed = own.filter(d => d.state === 'failed').length;
    return structuredClone({ ...m, waiting: own.length - failed, failed });
  };
  const calls: { call: string; body?: unknown }[] = [];
  const answer = async (path: string, method: string, data?: any) => {
    const call = `${method} ${path}`;
    calls.push({ call, ...(data === undefined ? {} : { body: structuredClone(data) }) });
    const refusal = await options.refuse?.(call, ApiError);
    if (refusal) throw refusal;
    const url = new URL(path, 'http://server/');
    const [, , kind, key, action] = url.pathname.split('/').map(decodeURIComponent);
    if (kind === 'outboundMessages') {
      if (!key) return { items: messages.map(count) };
      const found = messages.find(m => m.id === key);
      if (!found) throw new ApiError(404, 'NOT_FOUND');
      if (method === 'PATCH') found.sending = data.sending;
      return count(found);
    }
    if (!key) {
      const state = url.searchParams.get('state')!;
      if (options.pages) return options.pages(state, url.searchParams.get('before') ?? '');
      return { items: structuredClone(deliveries.filter(d => (d.state === 'failed') === (state === 'failed'))), next: '' };
    }
    const at = deliveries.findIndex(d => d.id === key);
    if (at < 0) throw new ApiError(404, 'NOT_FOUND');
    if (method === 'DELETE') { deliveries.splice(at, 1); return undefined; }
    if (action === 'retry') deliveries[at]!.state = 'pending';
    return structuredClone(deliveries[at]);
  };
  const request = (path: string, method = 'GET', data?: unknown) => answer(path, method, data);
  const blob = async (path: string) => { await answer(path, 'GET'); return new Blob(['<definitions/>']); };
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  installRouteModals(router, { describe: async () => ({ fields: [] }), history: { state: {} as Record<string, unknown>, replaceState(state: Record<string, unknown>) { this.state = state; } } });
  for (const path of paths) await router.push(path);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  const props = { api: outboundMessagesApi(request, blob), ...(file === 'OutboundMessages' ? {} : router.currentRoute.value.params) };
  const shell = await mountSfc(`/src/setup/${file}.vue`, props, ctx, server, app => { app.use(router); });
  // One mount per test: a second mount's hooks would run after this one removed window and document.
  ctx.after(() => { delete (globalThis as any).window; });
  await flush();
  return {
    ...shell, router, calls, messages, deliveries,
    path: () => router.currentRoute.value.fullPath,
    link: (name: string) => shell.root.find('a').find(a => words(a) === name)!,
    /** The calls since the last time, reads and writes. */
    seen: () => calls.splice(0).map(c => c.call),
    writes: () => calls.filter(c => !c.call.startsWith('GET')),
  };
}
