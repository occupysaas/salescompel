// Stand-ins shared by the failed flow interview tests.
import * as Vue from 'vue';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ApiError } from '../../src/api.ts';
import type { FlowFailure, FlowFailuresApi } from '../../src/setup/flow-failures-api.ts';
import { FlowFailuresState } from '../../src/setup/flow-failures.ts';

export const t = (key: string) => key;
export const entry = (id: string, over: Partial<FlowFailure> = {}): FlowFailure => ({
  id, flow: 'Case_Notify', version: 3, element: 'Call_Child > Send_Mail', elementKind: 'actionCalls', code: 'INVALID_INPUT', message: '0 recipients',
  source: 'after-save', recordId: '500000000000001AAA', runAs: '005000000000001AAA', runAsName: 'Ada', interviewGuid: 'guid-1', emailStatus: 'queued', failedAt: '2026-12-18T11:30:00Z', ...over });
export const page = (ids: string[], more = false) => ({ items: ids.map(id => entry(id)), more });
export const flows = [{ apiName: 'Case_Notify', label: 'Case notify' }, { apiName: 'Intake', label: 'Intake' }];
export function fakeApi(over: Partial<FlowFailuresApi> = {}): FlowFailuresApi {
  return { list: async () => page(['a', 'b']), get: async id => entry(id), remove: async () => {}, recipients: async () => [], setRecipients: async list => list, ...over };
}
export const make = (over: Partial<FlowFailuresApi> = {}, listFlows: () => Promise<unknown> = async () => flows) => Vue.reactive(new FlowFailuresState(t, fakeApi(over), { list: listFlows } as never)) as FlowFailuresState;
export function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(r => { resolve = r; }); return { promise, resolve }; }
export const refusal = (status: number, code: string, message: string) => Object.assign(new ApiError(status, code), { message });
export const settle = async () => { await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
export const ids = (state: FlowFailuresState) => state.items.map(i => i.id);
export const routerAt = async (path: string) => { const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push(path); return router; };
