import { api } from '../api.ts';
import type { RawNumber } from '../records/fields.ts';

export type Scalar = string | number | RawNumber | boolean | null;
export type Answer = Scalar | string[];
export type Answers = Record<string, Answer>;
export interface TextNode { text?: string; tag?: string; href?: string; children?: TextNode[] }
export interface Condition { field: string; operator: string; result: boolean | null; valueField?: string; value?: Scalar | Scalar[] }
export interface FieldView {
  name: string; label: string; help: string; required: boolean; scale: number; maxLength: number;
  type: 'text' | 'number' | 'currency' | 'checkbox' | 'date' | 'datetime' | 'longText' | 'displayText' |
    'dropdown' | 'radio' | 'checkboxGroup' | 'multiselect' | 'lookup' | 'email' | 'phone' | 'url' | 'toggle';
  value: Answer; valueLabel: string; choices: { id: string; label: string; value?: Scalar }[] | null;
  content: TextNode[] | null; visible: { logic: string; conditions: Condition[] } | null;
}
export interface ScreenView { name: string; back: boolean; pause: boolean; last: boolean; fields: FieldView[] }
export interface ScreenRun {
  id: string; revision: number; flowLabel: string; recordId: string; changed: boolean; resumed: boolean;
  status: 'paused' | 'running' | 'finished' | 'failed'; screen: ScreenView | null; pausedText: TextNode[] | null;
}
export interface FieldError { field: string; code: string; message: string }
export interface LookupRecord { id: string; name: string }
export interface MenuFlow { name: string; label: string; description: string }
export interface PausedRun {
  id: string; revision: number; flowName: string; flowLabel: string; reason: string; recordId: string;
  updatedAt: string; expiresAt: string;
}
const base = 'candidate/screenFlows';
const saved = (id: string) => base + '/-/runs/' + encodeURIComponent(id);
export type Step = 'next' | 'previous' | 'pause' | 'resume';
export const screenFlowsApi = {
  menu: async () => (await api<{ flows: MenuFlow[] }>(base)).flows,
  paused: async () => (await api<{ runs: PausedRun[] }>(base + '/-/runs?status=paused')).runs,
  start: (name: string, requestId: string, inputs: Record<string, unknown>) =>
    api<ScreenRun>(base + '/' + encodeURIComponent(name) + '/runs', 'POST', { requestId, inputs }),
  open: (id: string) => api<ScreenRun>(saved(id)),
  step: (id: string, action: Step, body: { revision: number; answers?: Answers; reason?: string }) =>
    api<ScreenRun>(saved(id) + '/' + action, 'POST', body),
  discard: (id: string) => api<void>(saved(id), 'DELETE'),
  lookup: async (id: string, field: string, q: string, signal?: AbortSignal) =>
    (await api<{ records: LookupRecord[] }>(saved(id) + '/lookup?' + new URLSearchParams({ field, q }), 'GET', undefined, signal)).records,
};
