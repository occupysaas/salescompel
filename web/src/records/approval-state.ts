import { api } from '../api.ts';
import { bootstrap, type SessionUser } from '../session.ts';
import { recordId } from './layout.ts';
import { errorCode } from './record-data.ts';
import { rows, type Query } from './query-rows.ts';
type Row = Record<string, unknown>;
export type ApprovalAction = 'Submit' | 'Approve' | 'Reject' | 'Removed' | 'Reassign';
export interface ApprovalStep { key: string; status: string; actor: string; comments: string; date: string; pending: boolean }
export interface ApprovalItem { id: string; target: string; object: string; name: string; submitter: string; date: string }
export type Post = (path: string, body: unknown) => Promise<unknown>;
const str = (v: unknown) => typeof v === 'string' ? v : '';
const name = (r: unknown, key: string) => str(((r as Row | null | undefined)?.[key] as Row | null | undefined)?.Name);
const postApi: Post = (path, body) => api(path, 'POST', body);
function approvalError(code: string, message = '') {
  if (code === 'INVALID_OPERATION' && message.startsWith("The submitter can't be the chosen approver")) return 'SUBMITTER_AS_APPROVER';
  // On approval actions this cross-reference error comes from the approver access check in approval_lock.go.
  return code === 'INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY' ? 'APPROVER_NO_ACCESS' : code;
}
interface Result { success?: boolean; errors?: { statusCode?: string; message?: string }[] | null }

// The Approval History panel of a record page (Plan 75): the request
// history newest first, and what the signed-in user can do now — submit when
// the object has an active process and nothing is pending, approve or reject
// their own pending work item, recall the request they submitted.
export class ApprovalState {
  steps: ApprovalStep[] = []; loading = false; error = ''; busy = false; actionError = '';
  pending: { id: string; actor: string }[] = [];
  canSubmit = false; workitem = ''; recallItem = '';
  private version = 0; private object = ''; private id = '';
  constructor(private query: Query = api, private post: Post = postApi, private user: () => Promise<SessionUser | null> = bootstrap,
    private patch: Post = (path, body) => api(path, 'PATCH', body)) {}
  async users(action: ApprovalAction) {
    const exclude = action === 'Reassign' ? undefined : (await this.user())?.id;
    const list = await rows('SELECT Id, Name FROM User WHERE IsActive = true ORDER BY Name, Id', this.query);
    return list.filter(r => r.Id !== exclude).map(r => ({ id: str(r.Id), name: str(r.Name) }));
  }
  cancel(): void { this.version++; }
  async open(object: string, id: string): Promise<void> {
    const version = ++this.version;
    this.object = object; this.id = id; this.loading = true; this.error = '';
    try {
      if (!recordId.test(id)) throw new Error('NOT_FOUND');
      const [me, processes, history, items] = await Promise.all([
        this.user(),
        this.query('process/approvals') as unknown as Promise<{ approvals?: Record<string, unknown[]> }>,
        // History is read as the StepsAndWorkitems subquery, the only form the
        // reference documents for ProcessInstanceHistory.
        rows(`SELECT Id, (SELECT Id, StepStatus, ActorId, Actor.Name, Comments, CreatedDate, IsPending FROM StepsAndWorkitems ORDER BY CreatedDate DESC, Id DESC) FROM ProcessInstance WHERE TargetObjectId = '${id}' ORDER BY CreatedDate DESC, Id DESC`, this.query)
          .then(instances => instances.flatMap(r => ((r.StepsAndWorkitems as { records?: Row[] } | null | undefined)?.records ?? []))),
        rows(`SELECT Id, ActorId, Actor.Name, ProcessInstance.SubmittedById FROM ProcessInstanceWorkitem WHERE ProcessInstance.TargetObjectId = '${id}' ORDER BY CreatedDate, Id`, this.query)]);
      if (version !== this.version) return;
      const user = me?.id ?? '';
      const active = Object.entries(processes.approvals ?? {}).some(([o, list]) => o.toLowerCase() === object.toLowerCase() && list.length > 0);
      this.steps = history.map(r => ({ key: str(r.Id), status: r.IsPending === true ? 'Pending' : str(r.StepStatus), actor: name(r, 'Actor') || str(r.ActorId),
        comments: str(r.Comments), date: str(r.CreatedDate), pending: r.IsPending === true }));
      this.pending = items.map(r => ({ id: str(r.Id), actor: name(r, 'Actor') || str(r.ActorId) }));
      this.canSubmit = active && items.length === 0;
      this.workitem = str(items.find(r => str(r.ActorId) === user)?.Id);
      this.recallItem = str(items.find(r => str((r.ProcessInstance as Row | null | undefined)?.SubmittedById) === user)?.Id);
    } catch (e) {
      if (version !== this.version) return;
      this.steps = []; this.pending = []; this.canSubmit = false; this.workitem = ''; this.recallItem = '';
      this.error = errorCode(e);
    } finally {
      if (version === this.version) this.loading = false;
    }
  }
  // act sends one request and reloads the history. It resolves true when the
  // request succeeded; a refused one leaves its code in actionError.
  async act(action: ApprovalAction, comments: string, actor = '', item = ''): Promise<boolean> {
    if (action === 'Reassign' && (!actor || !this.pending.some(r => r.id === item))) return false;
    const contextId = action === 'Reassign' ? item : action === 'Submit' ? this.id : action === 'Removed' ? this.recallItem : this.workitem;
    if (this.busy || !contextId) return false;
    this.busy = true; this.actionError = '';
    try {
      if (action === 'Reassign') {
        await this.patch('sobjects/ProcessInstanceWorkitem/' + item, { ActorId: actor });
        await this.open(this.object, this.id);
        return true;
      }
      const trimmed = comments.trim();
      if (Array.from(trimmed).length > 4000) {
        this.actionError = 'APPROVAL_COMMENT_TOO_LONG';
        return false;
      }
      const request: Row = { actionType: action, contextId };
      if (actor) request.nextApproverIds = [actor];
      if (trimmed) request.comments = trimmed;
      const [result] = await this.post('process/approvals', { requests: [request] }) as Result[];
      if (!result?.success) {
        const error = result?.errors?.[0];
        this.actionError = error?.statusCode === 'REQUIRED_FIELD_MISSING' && error.message?.includes('nextApproverIds')
          ? 'CHOOSE_APPROVER' : approvalError(str(error?.statusCode) || 'REQUEST_FAILED', error?.message);
        return false;
      }
      await this.open(this.object, this.id);
      return true;
    } catch (e) {
      this.actionError = approvalError(errorCode(e));
      return false;
    } finally {
      this.busy = false;
    }
  }
}

// The signed-in user's pending work items, for Home's Items to Approve. The
// target's object comes from its process (TableEnumOrId); its name from a
// query of that object, falling back to the ID for an object without Name.
export async function loadItemsToApprove(query: Query = api, user: () => Promise<SessionUser | null> = bootstrap): Promise<ApprovalItem[]> {
  const me = await user();
  if (!me || !recordId.test(me.id)) return [];
  const found = await rows(`SELECT Id, CreatedDate, ProcessInstance.TargetObjectId, ProcessInstance.ProcessDefinition.TableEnumOrId, ProcessInstance.SubmittedBy.Name FROM ProcessInstanceWorkitem WHERE ActorId = '${me.id}' ORDER BY CreatedDate, Id`, query);
  const items = found.map((r): ApprovalItem => {
    const instance = (r.ProcessInstance as Row | null | undefined) ?? {};
    return { id: str(r.Id), target: str(instance.TargetObjectId), object: str((instance.ProcessDefinition as Row | null | undefined)?.TableEnumOrId),
      name: '', submitter: name(instance, 'SubmittedBy'), date: str(r.CreatedDate) };
  });
  const byObject = new Map<string, string[]>();
  for (const it of items) if (/^[A-Za-z][A-Za-z0-9_]*$/.test(it.object) && recordId.test(it.target)) byObject.set(it.object, [...(byObject.get(it.object) ?? []), it.target]);
  const names = new Map<string, string>();
  await Promise.all([...byObject].map(async ([object, ids]) => {
    for (let i = 0; i < ids.length; i += 100) {
      const list = ids.slice(i, i + 100).map(id => `'${id}'`).join(',');
      for (const r of await rows(`SELECT Id, Name FROM ${object} WHERE Id IN (${list})`, query).catch(() => [])) names.set(str(r.Id), str(r.Name));
    }
  }));
  for (const it of items) it.name = names.get(it.target) || it.target;
  return items;
}
