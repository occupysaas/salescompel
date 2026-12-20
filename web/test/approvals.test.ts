import test from 'node:test';
import assert from 'node:assert/strict';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';

const RECORD = '001000000000001AAA', ME = '005000000000001AAA', BOSS = '005000000000002AAA', ITEM = '04i000000000001AAA';
const me = async () => ({ id: ME, name: 'Me', username: 'me@example.com', language: 'en_US', locale: 'en_US', timeZone: 'UTC' });

function server() {
  return createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: join(tmpdir(), 'p75-approvals-cache'), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
}

test('Approval History: what the signed-in user can do, requests sent and history reloaded', async () => {
  const vite = await server();
  try {
    const { ApprovalState } = await vite.ssrLoadModule('/src/records/approval-state.ts');
    const { default: Panel } = await vite.ssrLoadModule('/src/records/ApprovalPanel.vue');
    const { i18n } = await vite.ssrLoadModule('/src/i18n.ts');
    let pending = false;
    const query = async (path: string) => {
      if (path === 'process/approvals') return { approvals: { Account: [{ id: '04a000000000001AAA', name: 'Deal', object: 'Account', sortOrder: 1, description: null }] } };
      const q = decodeURIComponent(path.replace('query?q=', ''));
      if (q.includes('FROM StepsAndWorkitems')) return { records: pending ? [{ Id: '04g000000000001AAA', StepsAndWorkitems: { records: [
        { Id: ITEM, StepStatus: 'Pending', IsPending: true, ActorId: ME, Actor: { Name: 'Me' }, CreatedDate: '2026-12-20T10:01:00.000+0000' },
        { Id: '04h000000000001AAA', StepStatus: 'Started', IsPending: false, ActorId: BOSS, Actor: { Name: 'Boss <b>' }, Comments: 'please', CreatedDate: '2026-12-20T10:00:00.000+0000' }] } }] : [] };
      assert.match(q, /FROM ProcessInstanceWorkitem WHERE ProcessInstance\.TargetObjectId = '001000000000001AAA'/);
      return { records: pending ? [{ Id: ITEM, ActorId: ME, ProcessInstance: { SubmittedById: BOSS } }] : [] };
    };
    const sent: unknown[] = [];
    let answer: unknown = [{ success: true }];
    const post = async (path: string, body: unknown) => { assert.equal(path, 'process/approvals'); sent.push(body); pending = true; return answer; };
    const state = new ApprovalState(query, post, me);
    await state.open('Account', RECORD);
    assert.equal(state.canSubmit, true); assert.equal(state.workitem, ''); assert.equal(state.steps.length, 0);
    assert.equal(await state.act('Submit', ' please '), true);
    assert.deepEqual(sent[0], { requests: [{ actionType: 'Submit', contextId: RECORD, comments: 'please' }] });
    assert.equal(state.canSubmit, false); assert.equal(state.workitem, ITEM); assert.equal(state.recallItem, '');
    assert.deepEqual(state.steps.map((s: { status: string }) => s.status), ['Pending', 'Started']);
    answer = [{ success: false, errors: [{ statusCode: 'INSUFFICIENT_ACCESS_OR_READONLY', message: 'no', fields: [] }] }];
    assert.equal(await state.act('Approve', ''), false);
    assert.equal(state.actionError, 'INSUFFICIENT_ACCESS_OR_READONLY');
    assert.deepEqual(sent[1], { requests: [{ actionType: 'Approve', contextId: ITEM }] });

    for (const code of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages });
      for (const k of ['heading', 'submit', 'approve', 'reject', 'recall', 'comments', 'step', 'actor', 'date', 'empty', 'itemsHeading', 'itemsEmpty', 'record', 'submitter',
        'status.Started', 'status.Pending', 'status.Approved', 'status.Rejected', 'status.Removed', 'status.Reassigned', 'status.NoResponse']) assert.ok(messages['approval.' + k], `${code} ${k}`);
    }
    i18n.global.locale.value = 'en_US';
    const app = createSSRApp({ render: () => h(Panel, { object: 'Account', id: RECORD, state }) });
    app.use(i18n);
    const html = await renderToString(app);
    assert.match(html, /Approval History/); assert.match(html, /data-approval="Approve"/); assert.match(html, /data-approval="Reject"/);
    assert.doesNotMatch(html, /data-approval="Submit"/); assert.doesNotMatch(html, /data-approval="Removed"/);
    assert.match(html, /Boss &lt;b&gt;/); assert.match(html, /Submitted/);
  } finally {
    await vite.close();
  }
});

test('Items to Approve lists my work items with record names, falling back to the ID', async () => {
  const vite = await server();
  try {
    const { loadItemsToApprove } = await vite.ssrLoadModule('/src/records/approval-state.ts');
    const query = async (path: string) => {
      const q = decodeURIComponent(path.replace('query?q=', ''));
      if (q.includes('FROM ProcessInstanceWorkitem')) {
        assert.match(q, /WHERE ActorId = '005000000000001AAA'/);
        return { records: [
          { Id: ITEM, CreatedDate: '2026-12-20T10:00:00.000+0000', ProcessInstance: { TargetObjectId: RECORD, ProcessDefinition: { TableEnumOrId: 'Account' }, SubmittedBy: { Name: 'Rep' } } },
          { Id: '04i000000000002AAA', CreatedDate: '2026-12-20T11:00:00.000+0000', ProcessInstance: { TargetObjectId: '500000000000001AAA', ProcessDefinition: { TableEnumOrId: 'Case' }, SubmittedBy: { Name: 'Rep' } } }] };
      }
      if (q.includes('FROM Case')) throw new Error('INVALID_FIELD');
      assert.match(q, /SELECT Id, Name FROM Account WHERE Id IN \('001000000000001AAA'\)/);
      return { records: [{ Id: RECORD, Name: 'Acme' }] };
    };
    const items = await loadItemsToApprove(query, me);
    assert.deepEqual(items.map((i: { object: string; name: string; submitter: string }) => [i.object, i.name, i.submitter]),
      [['Account', 'Acme', 'Rep'], ['Case', '500000000000001AAA', 'Rep']]);
  } finally {
    await vite.close();
  }
});
