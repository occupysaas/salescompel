// Client for the Setup page's flow endpoints (candidate/flows). All of them need Modify All Data.
import { api } from '../api.ts';

export type Request = (path: string, method?: string, data?: unknown) => Promise<unknown>;
/** One part of a version that the runtime can't run (CandidateFlowReason). */
export interface FlowReason { element: string; name: string; code: string; message: string }
/** The support check's outcome; supported is true only when reasons is empty (CandidateFlowReport). */
export interface FlowReport { supported: boolean; reasons: FlowReason[] }
/** One flow in the list (CandidateFlow). processType and triggerType are the latest version's, '' when none. */
export interface Flow {
  apiName: string;
  label: string;
  description: string;
  activeVersion: number | null;
  latestVersion: number;
  processType: string;
  triggerType: string;
}
/** One numbered version (CandidateFlowVersion). status is the real one; declaredStatus is what the file says. */
export interface FlowVersion {
  number: number;
  status: 'Active' | 'Inactive';
  declaredStatus: string;
  label: string;
  processType: string;
  triggerType: string;
  deployedBy: string;
  deployedAt: string;
  report: FlowReport;
}
/** A flow with every version in number order (CandidateFlowDetail). */
export interface FlowDetail extends Flow { versions: FlowVersion[] }

const base = 'candidate/flows';
const enc = encodeURIComponent;
export const flowsApi = (request: Request = api) => ({
  list: () => request(base) as Promise<Flow[]>,
  get: (apiName: string) => request(`${base}/${enc(apiName)}`) as Promise<FlowDetail>,
  activate: (apiName: string, n: number) => request(`${base}/${enc(apiName)}/versions/${enc(String(n))}/activate`, 'POST') as Promise<FlowDetail>,
  deactivate: (apiName: string) => request(`${base}/${enc(apiName)}/deactivate`, 'POST') as Promise<FlowDetail>,
});
export type FlowsApi = ReturnType<typeof flowsApi>;
